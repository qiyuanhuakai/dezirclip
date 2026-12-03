import { createHash } from 'node:crypto';
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

export const MYGO_TOOLKIT_PATH = 'frontends/dzc-surface/internal/buildinfo/mygo-toolkit.json';
export const MYGO_TOOLKIT = JSON.parse(readFileSync(new URL('../' + MYGO_TOOLKIT_PATH, import.meta.url), 'utf8'));
export const MYGO_PATCH_ID = MYGO_TOOLKIT.id;
const { module: modulePath, version, module_sum: moduleSum, module_go_mod_sum: goModSum } = MYGO_TOOLKIT;
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex');

export function removeStartupCleanupCall(source) {
  const call = '\tgo cleanUpdateLeftovers()\n';
  if (source.split(call).length !== 2) throw new Error('Expected exactly one MyGo startup cleanup call');
  return source.replace(call, '');
}

export function patchVerifiedMyGoApp(source) {
  if (sha256(source) !== MYGO_TOOLKIT.upstream_app_sha256) throw new Error('MyGo app.go differs from the reviewed source');
  const patched = Buffer.from(removeStartupCleanupCall(source.toString('utf8')), 'utf8');
  if (sha256(patched) !== MYGO_TOOLKIT.patched_app_sha256) throw new Error('Patched MyGo app.go differs from the reviewed toolkit manifest');
  return patched;
}

function treeFiles(directory, prefix = '') {
  return readdirSync(join(directory, prefix), { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name, 'en')).flatMap(entry => {
    const path = prefix ? `${prefix}/${entry.name}` : entry.name;
    if (entry.isDirectory()) return treeFiles(directory, path);
    if (!entry.isFile()) throw new Error(`MyGo module contains a non-regular entry: ${path}`);
    return [{ path, sha256: sha256(readFileSync(join(directory, path))) }];
  });
}

function replacePatch(source, before, after) {
  if (source.split(before).length !== 2) throw new Error('Expected one reviewed MyGo patch site');
  return source.replace(before, after);
}

function windowsPatches(source) {
  // Clicks on a non-activating native flyout leave focus with its owner.
  const file = 'internal/windows/surface.go';
  let surface = replacePatch(source(file, '6b9cdb85684b730a94081b632ad82d0affab38310aa2da91e2ca0d9b3d14cf95'),
    '\t\tprocSetFocus.Call(hwnd)\n\t\tif s.buttons == 0 {',
    '\t\tif f := s.w.opts.Flyout; f == nil || f.Focusable {\n\t\t\tprocSetFocus.Call(hwnd)\n\t\t}\n\t\tif s.buttons == 0 {');
  surface = replacePatch(surface,
    '\tcase wmSetCursor:\n\t\tif loword(lp) == htClient {',
    `\tcase wmSetCursor:
		if s.w.dragCursor != 0 {
			procSetCursor.Call(s.w.dragCursor)
			return 1, true
		}
		if loword(lp) == htClient {`);
  surface = replacePatch(surface, '\ts.cursor = c\n\tvar pt point', `\ts.cursor = c
	if s.w.dragCursor != 0 {
		return
	}
	var pt point`);

  const windowFile = 'internal/windows/window.go';
  let window = source(windowFile, '3684e7e8cab7878d4bf24c88c7b5534ee7a3a3c082ca2503fce1608ec19a6452');
  window = replacePatch(window, '\tparent *window\n', '\tparent *window\n\tdragCursor uintptr\n');
  window = replacePatch(window, '\tcase wmMove:\n', `\tcase 0x0216: // WM_MOVING
		if w.dragCursor != 0 {
			procSetCursor.Call(w.dragCursor)
		}
	case wmSetCursor:
		if w.dragCursor != 0 {
			procSetCursor.Call(w.dragCursor)
			return 1, true
		}
	case wmMove:
`);
  window = replacePatch(window, `func (w *window) StartDrag() {
	procReleaseCapture.Call()
	procSendMessageW.Call(w.hwnd, wmNCLButtonDown, htCaption, 0)
}`, `func (w *window) StartDrag() {
	procReleaseCapture.Call()
	w.dragCursor = cursorHandle(platform.CursorMove)
	if w.dragCursor != 0 {
		previous, _, _ := procSetCursor.Call(w.dragCursor)
		defer func() {
			w.dragCursor = 0
			procSetCursor.Call(previous)
		}()
	}
	// Keep the native move loop for snapping, release and Escape.
	var pos point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pos)))
	screenPoint := uintptr(uint16(pos.X)) | uintptr(uint16(pos.Y))<<16
	procSendMessageW.Call(w.hwnd, wmNCLButtonDown, htCaption, screenPoint)
}`);
  window = replacePatch(window, `	w.addFrame(&outer, menu, dpi)
	w.place(outer, 0)
	if !w.captionless() {`, `	w.addFrame(&outer, menu, dpi)
	flags := uintptr(0)
	if w.opts.Panel && w.captionless() && !w.opts.Resizable && w.movable &&
		w.minW > 0 && w.minH > 0 && r.Width >= w.minW && r.Height >= w.minH &&
		(r.Width == w.minW || r.Height == w.minH) {
		// The default WM_WINDOWPOSCHANGING can impose a caption-height
		// minimum on this frameless panel. Keep its explicit compact size.
		const swpNoSendChanging = 0x0400
		flags = swpNoSendChanging
	}
	w.place(outer, flags)
	if !w.captionless() {`);
  return [[file, Buffer.from(surface)], [windowFile, Buffer.from(window)]];
}

function linuxPatches(source) {
  const surfaceFile = 'internal/linux/surface.go';
  let surface = source(surfaceFile, 'c237ca2fa47ae19e19d77b69ad8f5ccdbfa2d3202b9f94e7cef874cc3c244481')
    .replace('cairoPaint                  func(cr ptr)', `cairoPaint                  func(cr ptr)
	cairoGetGroupTarget        func(cr ptr) ptr
	cairoSurfaceGetType        func(s ptr) int32
	cairoSurfaceFlush          func(s ptr)`)
    .replace('mustBind(c, &cairoPaint, "cairo_paint")', `mustBind(c, &cairoPaint, "cairo_paint")
		mustBind(c, &cairoGetGroupTarget, "cairo_get_group_target")
		mustBind(c, &cairoSurfaceGetType, "cairo_surface_get_type")
		mustBind(c, &cairoSurfaceFlush, "cairo_surface_flush")`)
    .replace('cairoPaint(s.cr)\n\tcairoSurfaceDestroy(img)', `cairoPaint(s.cr)
	// GTK copies this back buffer to X11 after the draw callback returns.
	// Flush any deferred Cairo writes before GTK reads the drawable.
	const cairoSurfaceTypeXlib = 3
	target := cairoGetGroupTarget(s.cr)
	if cairoSurfaceGetType(target) == cairoSurfaceTypeXlib {
		cairoSurfaceFlush(target)
	}
	cairoSurfaceDestroy(img)`);
  surface = replacePatch(surface, 'gdkEventGetSourceDevice     func(e ptr) ptr', `gdkEventGetSourceDevice     func(e ptr) ptr
	gdkEventGetCoords           func(e ptr, x, y *float64) bool
	gdkEventGetState            func(e ptr, state *uint32) bool
	cbSurfaceEnter             ptr`);
  surface = replacePatch(surface, 'mustBind(d, &gdkEventGetSourceDevice, "gdk_event_get_source_device")', `mustBind(d, &gdkEventGetSourceDevice, "gdk_event_get_source_device")
		mustBind(d, &gdkEventGetCoords, "gdk_event_get_coords")
		mustBind(d, &gdkEventGetState, "gdk_event_get_state")`);
  surface = replacePatch(surface, 'connect(s.area, "leave-notify-event", cbSurfaceLeave, data)', `connect(s.area, "leave-notify-event", cbSurfaceLeave, data)
	if !s.w.b.onX11 {
		connect(s.area, "enter-notify-event", cbSurfaceEnter, data)
	}`);
  surface = replacePatch(surface, 'connect(s.area, "button-release-event", cbSurfaceButton, data)', `if s.w.layer {
		connect(s.area, "button-release-event", relativeRelease, data)
	}
	connect(s.area, "button-release-event", cbSurfaceButton, data)`);
  surface = replacePatch(surface, '// GdkEventCrossing: mode 72; only normal crossings leave.', `// A Wayland compositor can deliver enter without a follow-up motion.
	// A normal crossing carries the new pointer position for hover.
	cbSurfaceEnter = purego.NewCallback(func(widget, event, data ptr) bool {
		s := b().surfaceOf(data)
		if s == nil || field[int32](event, 72) != 0 || s.emulated(event) {
			return false
		}
		var x, y float64
		if !gdkEventGetCoords(event, &x, &y) {
			return false
		}
		var state uint32
		gdkEventGetState(event, &state)
		pointer, pressure := eventDevice(event)
		s.send(platform.SurfaceEvent{Kind: platform.PointerMove, X: x, Y: y, Mods: gdkMods(state), Pointer: pointer, Pressure: pressure})
		return false
	})
	// GdkEventCrossing: mode 72; only normal crossings leave.`);
  const windowFile = 'internal/linux/window.go';
  let window = replacePatch(source(windowFile, '6daca09642185068201a1220b1efe08a93a39fd337fa1cc88cb8ced5afacd1fc'),
    `func (w *window) StartDrag() {
	if !w.press.hasPressed {
		return
	}
	if !w.undecorated() {`, `func (w *window) StartDrag() {
	if !w.press.hasPressed {
		return
	}
	if w.layer && w.press.button == 1 {
		w.beginLayerMove(-1)
		return
	}
	// A native X11 title bar with maximization disabled can hand off
	// the press right away, without waiting for client-side motion.
	direct := w.b.onX11 && w.surface != nil && !w.opts.Maximizable && !w.IsMaximized()
	if direct {
		// A user move takes precedence over any pending placement request.
		w.requested, w.placing = nil, false
		w.dragPending = false
	}
	if !w.undecorated() || direct {`);
  window = replacePatch(window, `func (w *window) TitleBarDoubleClicked() {
	if w.IsMaximized() {
		w.Unmaximize()
	} else {
		w.Maximize()
	}
}`, `func (w *window) TitleBarDoubleClicked() {
	if w.IsMaximized() {
		w.Unmaximize()
	} else if !w.b.onX11 || w.surface == nil || w.opts.Maximizable {
		w.Maximize()
	}
}`);
  window = replacePatch(window, '\tconnectAfter(w.win, "map", cbWindowMap, data)', `\tconnectAfter(w.win, "map", cbWindowMap, data)
	if w.layer {
		connect(w.win, "unmap", relativeUnmap, data)
	}`);
  window = replacePatch(window, '\tconnect(w.web, "button-press-event", cbButtonPress, data)', `\tconnect(w.web, "button-press-event", cbButtonPress, data)
	if w.layer {
		gtkWidgetAddEvents(w.web, 1<<9) // GDK_BUTTON_RELEASE_MASK
		connect(w.web, "button-release-event", relativeRelease, data)
	}`);
  window = replacePatch(window, '\tw.closeWebViews()\n\tw.closed = true', '\tw.cancelLayerMove()\n\tw.closeWebViews()\n\tw.closed = true');
  window = replacePatch(window, `\t\tw.altAlone = false
		// GdkEventButton: time 20, button 52, x_root 64, y_root 72.`, `\t\t// The surface counts clicks itself. GTK's additional double-click
		// event must not cancel the drag started by the actual press.
		if w.layer && field[int32](event, 0) != 4 {
			return false
		}
		w.altAlone = false
		// GdkEventButton: time 20, button 52, x_root 64, y_root 72.`);
  window = replacePatch(window, '\t\tw.layerMove = nil', '\t\tw.cancelLayerMove()');
  window = replacePatch(window, 'w.layerMove = &layerMove{edge: edge, start: w.layerBounds()}', 'w.beginLayerMove(edge)');
  window = replacePatch(window, 'w.layerMove != nil && w.moveLayer(event)', 'w.layerMove != nil');
  window = replacePatch(window, '\tlayerMove *layerMove', '\tlayerMove *layerMove\n\tlayerMoveEnded func()');
  window = replacePatch(window, `\tif w.layer {
		// The compositor moves toplevels only: a layer surface follows the
		// pointer itself.
		w.layerMove = &layerMove{edge: -1, start: w.layerBounds()}
		return w.moveLayer(event)
	}
`, '');
  const layerFile = 'internal/linux/layer.go';
  let layer = replacePatch(source(layerFile, '8cf9bf275af749617bdfb153c3552a59e3d122487833cdc9e3f4c8276447846e'),
    `\tm := gdkDisplayGetMonitorAtPoint(gdkDisplayGetDefault(), int32(x), int32(y))
\tvar g gdkRectangle
\tgdkMonitorGetGeometry(m, &g)
\tgtkLayerSetMonitor(w.win, m)`, `\tdisplay := gdkDisplayGetDefault()
\tm := gdkDisplayGetMonitorAtPoint(display, int32(x), int32(y))
\tvar g gdkRectangle
\tgdkMonitorGetGeometry(m, &g)
\t// GTK remaps a layer when its explicit monitor changes. Keep the
\t// compositor's output while placing the layer on that same output.
\tif gw := gtkWidgetGetWindow(w.win); gw == 0 || !gtkWidgetGetMapped(w.win) || gdkDisplayGetMonitorAtWin(display, gw) != m {
\t\tgtkLayerSetMonitor(w.win, m)
\t}`);
  layer = replacePatch(layer, '\t"math"\n', '');
  layer = replacePatch(layer, '\tgtkLayerInitForWindow(w.win)', '\tinitRelativeLayerInput()\n\tgtkLayerInitForWindow(w.win)');
  layer = replacePatch(layer, `\tstart platform.Rect // the bounds as the button pressed
}

// moveLayer moves or resizes a layer surface after the pointer while the
// button stays down, and reports whether it still does. The pointer's
// coordinates count from the surface, which moves under it: it has gone
// as far as the surface moved, and as the pointer moved in it since the
// press.
func (w *window) moveLayer(event ptr) bool {
	// GdkEventMotion: state 48, x_root 64, y_root 72.
	if field[uint32](event, 48)&(1<<8) == 0 {
		w.layerMove = nil
		return false
	}
	m, now := w.layerMove, w.layerBounds()
	dx := now.X - m.start.X + int(math.Round(field[float64](event, 64)-w.press.rootX))
	dy := now.Y - m.start.Y + int(math.Round(field[float64](event, 72)-w.press.rootY))`, `\tstart platform.Rect // the bounds as the button pressed
	relative, observer, device, pressSurface ptr
	tick uint32
	dx, dy float64
	lastX, lastY int
	moving, released bool
}

func (w *window) applyLayerMove(dx, dy int) {
	m, now := w.layerMove, w.layerBounds()`);
  layer = replacePatch(layer, '\treturn true\n}\n\n// layerBounds', '}\n\n// layerBounds');
  const relativeSource = readFileSync(new URL('../frontends/dzc-surface/internal/buildinfo/patches/wayland-relative-pointer.go.in', import.meta.url), 'utf8').replaceAll('\r\n', '\n');
  return [[surfaceFile, Buffer.from(surface)], [windowFile, Buffer.from(window)], [layerFile, Buffer.from(layer)],
    ['internal/linux/dezirclip_relative_pointer.go', Buffer.from(relativeSource)]];
}

function layerMoveObserver(source) {
  const file = 'window.go';
  const window = replacePatch(source(file, '26750befc34219f2ef3f47addc4102d3beec906fee236abfbf9ba9c2d1fe9e55'),
    'func (w *Window) NativeHandle() uintptr { return get(w, platform.Window.Handle) }',
    `func (w *Window) NativeHandle() uintptr { return get(w, platform.Window.Handle) }

// SetLayerMoveEnded observes completed user moves on a Wayland layer surface.
// Programmatic placement and cancellation do not invoke it.
func (w *Window) SetLayerMoveEnded(fn func()) bool {
	return get(w, func(native platform.Window) bool {
		layer, ok := native.(interface{ SetLayerMoveEnded(func()) bool })
		return ok && layer.SetLayerMoveEnded(fn)
	})
}`);
  return [file, Buffer.from(window)];
}

function shortcutKeyPatches(source) {
  const parserFile = 'internal/accelerator/accelerator.go';
  const parser = replacePatch(source(parserFile, '83672e838b11ea02c9326e4cd35885275dc6c3d57cf65278eabf49273a6f1bf1'),
    '\t"numdiv":             "NumDiv",\n',
    `\t"numdiv":             "NumDiv",
\t"pause":              "Pause",
\t"contextmenu":        "ContextMenu",
\t"intlbackslash":      "IntlBackslash",
\t"numpadenter":        "NumpadEnter",
\t"numpadequal":        "NumpadEqual",
\t"numpadseparator":    "NumpadSeparator",
`);
  const keysymFile = 'internal/accelerator/keysym.go';
  const keysyms = replacePatch(source(keysymFile, '416d2b289fb11ccf39a685fc0b2bbde53ac0909586027f632d1c11891219a67c'),
    '\t"NumMult": "KP_Multiply", "NumDiv": "KP_Divide",\n',
    `\t"NumMult": "KP_Multiply", "NumDiv": "KP_Divide",
\t"Pause": "Pause", "ContextMenu": "Menu", "IntlBackslash": "less",
\t"NumpadEnter": "KP_Enter", "NumpadEqual": "KP_Equal", "NumpadSeparator": "KP_Separator",
`);
  return [[parserFile, Buffer.from(parser)], [keysymFile, Buffer.from(keysyms)]];
}

export function prepareMyGoPatch({ run, go, moduleRoot, outputRoot, env }) {
  const goRun = argv => run(go, argv, { cwd: moduleRoot, env });
  const downloaded = JSON.parse(goRun(['mod', 'download', '-json', `${modulePath}@${version}`]));
  if (downloaded.Path !== modulePath || downloaded.Version !== version || downloaded.Sum !== moduleSum
    || downloaded.GoModSum !== goModSum || !downloaded.Dir || downloaded.Error) throw new Error('MyGo module checksums differ from the reviewed dependency');
  goRun(['mod', 'verify']);
  const originalApp = readFileSync(join(downloaded.Dir, 'app.go'));
  const patchedApp = patchVerifiedMyGoApp(originalApp);
  const originalFiles = treeFiles(downloaded.Dir);
  const patchRoot = mkdtempSync(join(outputRoot, '.mygo-build-'));
  const patchedModule = join(patchRoot, 'mygo');
  for (const { path } of originalFiles) {
    const destination = join(patchedModule, path);
    mkdirSync(dirname(destination), { recursive: true });
    copyFileSync(join(downloaded.Dir, path), destination);
    chmodSync(destination, 0o644);
  }
  if (JSON.stringify(treeFiles(patchedModule)) !== JSON.stringify(originalFiles)) throw new Error('MyGo source changed while creating the isolated copy');
  function verifiedSource(path, digest) {
    const bytes = readFileSync(join(patchedModule, path));
    if (sha256(bytes) !== digest) throw new Error(`Unreviewed MyGo source: ${path}`);
    return bytes.toString('utf8');
  }
  const changes = new Map([['app.go', patchedApp], layerMoveObserver(verifiedSource),
    ...windowsPatches(verifiedSource), ...linuxPatches(verifiedSource), ...shortcutKeyPatches(verifiedSource)]);
  if (JSON.stringify([...changes.keys()]) !== JSON.stringify(MYGO_TOOLKIT.changed_files)) {
    throw new Error('MyGo patch file list differs from the reviewed toolkit manifest');
  }
  for (const [path, bytes] of changes) writeFileSync(join(patchedModule, path), bytes);
  const patchedFiles = treeFiles(patchedModule);
  const expectedFiles = originalFiles.map(file => changes.has(file.path) ? { ...file, sha256: sha256(changes.get(file.path)) } : file);
  const originalPaths = new Set(originalFiles.map(({ path }) => path));
  const expectedAdded = [...changes].filter(([path]) => !originalPaths.has(path))
    .map(([path, bytes]) => ({ path, sha256: sha256(bytes) }));
  if (JSON.stringify(patchedFiles.filter(({ path }) => originalPaths.has(path))) !== JSON.stringify(expectedFiles)
    || JSON.stringify(patchedFiles.filter(({ path }) => !originalPaths.has(path))) !== JSON.stringify(expectedAdded)) {
    throw new Error('MyGo patch changed unexpected module files');
  }
  const modfile = join(patchRoot, 'surface.mod');
  const sumfile = join(patchRoot, 'surface.sum');
  copyFileSync(join(moduleRoot, 'go.mod'), modfile);
  copyFileSync(join(moduleRoot, 'go.sum'), sumfile);
  goRun(['mod', 'edit', `-modfile=${modfile}`,
    `-replace=${modulePath}@${version}=${patchedModule}`,
    `-replace=github.com/qiyuanhuakai/dezirclip/clients/go=${resolve(moduleRoot, '../../clients/go')}`]);
  const modfileHash = sha256(readFileSync(modfile));
  const sumfileHash = sha256(readFileSync(sumfile));
  return {
    modfile, patchedModule,
    proof: {
      ...MYGO_TOOLKIT,
      upstream_tree_sha256: sha256(JSON.stringify(originalFiles)), patched_tree_sha256: sha256(JSON.stringify(patchedFiles)),
      file_count: patchedFiles.length,
    },
    verifyUnchanged() {
      if (JSON.stringify(treeFiles(patchedModule)) !== JSON.stringify(patchedFiles)
        || JSON.stringify(treeFiles(downloaded.Dir)) !== JSON.stringify(originalFiles)
        || sha256(readFileSync(modfile)) !== modfileHash || sha256(readFileSync(sumfile)) !== sumfileHash) {
        throw new Error('MyGo module inputs changed while building; unpublished output retained for diagnosis');
      }
    },
  };
}
