import { createHash } from 'node:crypto';
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

export const MYGO_TOOLKIT_PATH = 'frontends/dzc-surface/internal/buildinfo/mygo-toolkit.json';
export const MYGO_TOOLKIT = JSON.parse(readFileSync(new URL('../' + MYGO_TOOLKIT_PATH, import.meta.url), 'utf8'));
export const MYGO_PATCH_ID = MYGO_TOOLKIT.id;
const { module: modulePath, version, module_sum: moduleSum, module_go_mod_sum: goModSum } = MYGO_TOOLKIT;
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex');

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
  const file = 'internal/windows/surface.go';
  let surface = replacePatch(source(file, '69c941235c60ef5569405f3caf5eebbbfaa01df23f5c169d15cf9d712487ad6c'),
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
  let window = source(windowFile, '39ee049c10833421fcf74c258ea5107b131d8cc22a80d4bc6874e26ceaeccdc2');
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
  let surface = replacePatch(source(surfaceFile, '01fde289b72afcbecf52d6f41ef855b98a85bffad2d98b48d80ecef400911a97'),
    'cairoPaint                  func(cr ptr)', `cairoPaint                  func(cr ptr)
	cairoGetGroupTarget        func(cr ptr) ptr
	cairoSurfaceGetType        func(s ptr) int32
	cairoSurfaceFlush          func(s ptr)`);
  surface = replacePatch(surface, 'mustBind(c, &cairoPaint, "cairo_paint")', `mustBind(c, &cairoPaint, "cairo_paint")
		mustBind(c, &cairoGetGroupTarget, "cairo_get_group_target")
		mustBind(c, &cairoSurfaceGetType, "cairo_surface_get_type")
		mustBind(c, &cairoSurfaceFlush, "cairo_surface_flush")`);
  surface = replacePatch(surface, 'cairoPaint(s.cr)\n\tcairoSurfaceDestroy(img)', `cairoPaint(s.cr)
	// GTK copies this back buffer to X11 after the draw callback returns.
	// Flush any deferred Cairo writes before GTK reads the drawable.
	const cairoSurfaceTypeXlib = 3
	target := cairoGetGroupTarget(s.cr)
	if cairoSurfaceGetType(target) == cairoSurfaceTypeXlib {
		cairoSurfaceFlush(target)
	}
	cairoSurfaceDestroy(img)`);
  surface = replacePatch(surface, 'connect(s.area, "button-release-event", cbSurfaceButton, data)', `if s.w.layer {
		connect(s.area, "button-release-event", relativeRelease, data)
	}
	connect(s.area, "button-release-event", cbSurfaceButton, data)`);
  const windowFile = 'internal/linux/window.go';
  let window = replacePatch(source(windowFile, 'e78266b1146cbe53f0088726831103e49ee55aaf9aa12c75925c574774b1f976'),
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
  window = replacePatch(window, `\t\tw.layerPressed()
		w.altAlone = false
		// GdkEventButton: time 20, button 52, x_root 64, y_root 72.`, `\t\t// The surface counts clicks itself. GTK's additional double-click
		// event must not cancel the drag started by the actual press.
		if w.layer && field[int32](event, 0) != 4 {
			return false
		}
		w.layerPressed()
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
  let layer = replacePatch(source(layerFile, '02877fb1805ec2dbe25f441fb12b2f43db0e47413fb55adcc0d356c8f4edf917'),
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
  const window = replacePatch(source(file, 'f9913cabbfffa48034061f26624cf4de4b4bae85e12b77e907ad1683329424c6'),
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
  const parser = replacePatch(source(parserFile, '846ea4dc763d9044ee9597a5c578fc129f64ec31c6c2697657308e0bdb95905c'),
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
  const changes = new Map([layerMoveObserver(verifiedSource),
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
