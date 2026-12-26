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
  let surface = replacePatch(source(file, '0e6a22020fa3b5b4e9c0baf44b14f41d9a46901a9ca9acf139465bad1eb76c4f'),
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
  surface = replacePatch(surface, 'func (s *surface) takeKeyboard() {\n\tif !s.w.focusable() {',
    'func (s *surface) takeKeyboard() {\n\tif !s.w.focusable() || s.w.passivePointer && !s.w.IsFocused() {');

  const windowFile = 'internal/windows/window.go';
  let window = source(windowFile, '179097c8f0d1e8e5b7f7596b954d54be39cb01bbd1710b362013ff721a88e871');
  window = replacePatch(window, '\tparent *window\n', '\tparent *window\n\tdragCursor uintptr\n\tpassivePointer bool\n');
  window = replacePatch(window, 'if m == wmMouseActivate && !w.focusable() {',
    'if m == wmMouseActivate && (!w.focusable() || w.passivePointer && !w.IsFocused()) {');
  window = replacePatch(window, 'func (w *window) focusable() bool {', `func (w *window) SetPassivePointer() {
	// MA_NOACTIVATE alone can still clear the external foreground between
	// physical button down and up. Explicit Focus uses SetForegroundWindow.
	w.setExStyle(wsExNoActivate, true)
	w.passivePointer = true
}

func (w *window) focusable() bool {`);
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

function windowsAccessibilityPatches(source) {
  const providerFile = 'internal/windows/surface_access.go';
  let provider = source(providerFile, '15d2cdcff749bac7fae3718a1c93a1eadc46fbe1439a36bc5d73bb346dc2dc48');
  provider = replacePatch(provider, '\t"slices"\n', '\t"slices"\n\t"strconv"\n');
  provider = replacePatch(provider, `	case ifaceSelection:
		// A list, table or grid choosing its rows.
		return (n.Role == platform.RoleList || n.Role == platform.RoleTree || n.Role.Tabular()) && n.States&platform.AccessSelectable != 0`, `	case ifaceSelection:
		// A tab list owns the selection of its tabs.
		return n.Role == platform.RoleTabList ||
			(n.Role == platform.RoleList || n.Role == platform.RoleTree || n.Role.Tabular()) && n.States&platform.AccessSelectable != 0`);
  provider = replacePatch(provider, `// setRangeValue moves a slider toward a value, as the arrow keys do.
func (e *uiaElement) setRangeValue(v float64) uintptr {
	switch {
	case e.n.Actions&platform.ActionIncrement == 0:`, `// setRangeValue passes an absolute value to sliders that provide a setter.
func (e *uiaElement) setRangeValue(v float64) uintptr {
	switch {
	case e.n.Actions&platform.ActionSetValue != 0:
		if math.IsNaN(v) || math.IsInf(v, 0) || v < e.n.Min || v > e.n.Max {
			return eInvalidArg
		}
		return e.act(platform.AccessSetValue, strconv.FormatFloat(v, 'g', -1, 64))
	case e.n.Actions&platform.ActionIncrement == 0:`);

  const accessFile = 'ui/access.go';
  let access = source(accessFile, '37bddff70369eb93df37a76ce485fab349f17c183eb9a2c08c5a4e8b039f9d85');
  access = replacePatch(access, '\t"slices"\n', '\t"slices"\n\t"strconv"\n');
  access = replacePatch(access, `	if x := e.ext[id]; x != nil {
		if _, ok := x.widget.(accessEditor); ok {
			a |= platform.ActionSetValue
		}
	}`, `	if x := e.ext[id]; x != nil {
		switch x.widget.(type) {
		case accessEditor, accessRangeSetter:
			a |= platform.ActionSetValue
		}
	}`);
  access = replacePatch(access, '// accessEditor is a widget', `// accessRangeSetter applies a numeric accessibility action to a range control.
type accessRangeSetter func(float64)

// accessEditor is a widget`);
  access = replacePatch(access, `	case platform.AccessSetValue, platform.AccessInsertText:
		if ed == nil {`, `	case platform.AccessSetValue:
		if x != nil {
			if set, ok := x.widget.(accessRangeSetter); ok {
				an := platform.AccessNode{States: x.states}
				if x.props != nil {
					x.props.describe(&an)
				}
				v, err := strconv.ParseFloat(ev.Text, 64)
				if err == nil && v >= x.min && v <= x.max && an.States&platform.AccessReadOnly == 0 {
					e.handle(func() { set(v) })
				}
				return
			}
		}
		fallthrough
	case platform.AccessInsertText:
		if ed == nil {`);

  const basesFile = 'ui/bases.go';
  const bases = replacePatch(source(basesFile, '8cb3e1c125ef3ca971cb5dab3c9f008103ef94959593f66dec7403578d5bc06c'),
    `	set := func(v float64) { setByUser(e, id, value, snap(max(from, min(v, to)), from, to, o.Step)) }
	el.OnPointer(func(ev PointerEvent) {`, `	set := func(v float64) { setByUser(e, id, value, snap(max(from, min(v, to)), from, to, o.Step)) }
	e.x(id).widget = accessRangeSetter(set)
	el.OnPointer(func(ev PointerEvent) {`);
  return [[providerFile, Buffer.from(provider)], [accessFile, Buffer.from(access)], [basesFile, Buffer.from(bases)]];
}

// The retained tree knows which control the pointer actually hit, including
// nested SDK fields. Never activate a window for programmatic widget focus.
function editorPointerPatches(source) {
  const engineFile = 'ui/engine.go';
  const engine = replacePatch(source(engineFile, 'f3e62da12a2d7a133b555c2192871cd0f4a3e8ce35d6d8470e9cd247261d0468'),
    'type Context struct {', `// SetEditorPress installs a window-local callback for primary presses in editable fields.
func (c *Context) SetEditorPress(fn func()) { c.editorPress = fn }

type Context struct {
	editorPress func()`);
  const inputFile = 'ui/input.go';
  const input = replacePatch(source(inputFile, 'acdf4755c4dc49f3ac89fd79597ff31b42cd59c56426140b7a9ffd89ed8318d1'),
    '	e.pointerTo(target, PointerPress, p, button, clicks)', `	if button == 0 && e.ctx.editorPress != nil && e.n(target).flags&flagTextInput != 0 {
		if x := e.ext[target]; x != nil {
			if ro, ok := x.widget.(interface{ isReadOnly() bool }); !ok || !ro.isReadOnly() {
				e.handle(e.ctx.editorPress)
			}
		}
	}
	e.pointerTo(target, PointerPress, p, button, clicks)`);
  return [[engineFile, Buffer.from(engine)], [inputFile, Buffer.from(input)]];
}

// Backport the deferred-frame fix from egoist/mygo#3043 (beta.7).
// Remove when the pinned toolkit includes the guard in glideWheels.
function wheelTimingPatch(source) {
  const file = 'ui/wheel.go';
  const wheel = source(file, 'c318efb96fb96bfb7e2ded52ad4cc817839071eda137a970b1e6a9164eeef8ae');
  const step = '\t\tf := float32(1)\n\t\tif el := now.Sub(g.start); el < wheelDuration {';
  return [file, Buffer.from(replacePatch(wheel, step, `		// This frame may have been queued before the wheel event arrived.
		// A negative step would hit the wrong edge and discard the glide.
		if now.Before(g.start) {
			g.start = now
		}
${step}`))];
}

function linuxPatches(source) {
  const surfaceFile = 'internal/linux/surface.go';
  // GTK4 presents textures directly. Only retain the layer drag release
  // handling from the former GTK3 surface patch.
  const surface = replacePatch(source(surfaceFile, '692fe3ac4eb63292ec8953604888f43fb786b2c2c26df512cf4e0d1753fa24fb'),
    'case gdkButtonPress, gdkButtonRelease:\n\t\tif typ == gdkButtonPress', `case gdkButtonPress, gdkButtonRelease:
		if typ == gdkButtonRelease {
			s.w.finishLayerPointer(event)
		}
		if typ == gdkButtonPress`);

  const windowFile = 'internal/linux/window.go';
  let window = replacePatch(source(windowFile, '38a8a24aa8beab6734e3ed504749a99f28fb2dc43fd2147a491da8f271dd8506'),
    `func (w *window) StartDrag() {
	if !w.press.hasPressed || w.popover {
		return
	}
	if !w.undecorated() {`, `func (w *window) StartDrag() {
	if !w.press.hasPressed || w.popover {
		return
	}
	if w.layer && w.press.button == 1 {
		w.beginLayerMove(-1)
		return
	}
	// A non-maximizable native title bar can move without reserving a
	// double-click gesture or waiting for client-side motion.
	direct := w.b.onX11 && w.surface != nil && !w.opts.Maximizable && !w.IsMaximized()
	if direct {
		w.requested = nil
		w.dragPending = false
	}
	if !w.undecorated() || direct {`);
  // GTK may constrain the initial position-only request before the first
  // setBounds. There is no earlier size to compare in an empty/singleton history.
  window = replacePatch(window, 'case slices.Contains(w.asked[:len(w.asked)-1],',
    'case len(w.asked) > 1 && slices.Contains(w.asked[:len(w.asked)-1],');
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
  window = replacePatch(window, '\tconnectAfter(w.win, "map", cbWindowMap, data)', `	connectAfter(w.win, "map", cbWindowMap, data)
	if w.layer {
		connect(w.win, "unmap", relativeUnmap, data)
	}`);
  window = replacePatch(window, '\tw.closeWebViews()\n\tw.closed = true', '\tw.cancelLayerMove()\n\tw.closeWebViews()\n\tw.closed = true');
  window = replacePatch(window, '\tw.layerMove = nil\n\tw.forgetPress()', '\tw.cancelLayerMove()\n\tw.forgetPress()');
  window = replacePatch(window, '\tlayerMove *layerMove', '\tlayerMove *layerMove\n\tlayerMoveEnded func()');
  window = replacePatch(window, `	case gdkButtonPress, gdkMotionNotify:
		return w.edgeEvent(event, typ)`, `	case gdkButtonRelease:
		w.top().finishLayerPointer(event)
	case gdkButtonPress, gdkMotionNotify:
		return w.edgeEvent(event, typ)`);
  window = replacePatch(window, 'if w.layerMove != nil && w.moveLayer(sx, sy, state) {', 'if w.layerMove != nil {');
  window = replacePatch(window, 'w.layerMove = &layerMove{edge: edge, start: w.layerBounds()}', 'w.beginLayerMove(edge)');
  window = replacePatch(window, `	if w.layer {
		// The compositor moves toplevels only: a layer surface follows the
		// pointer itself.
		w.layerMove = &layerMove{edge: -1, start: w.layerBounds()}
		return w.moveLayer(x, y, state)
	}
`, '');

  window = replacePatch(window, '\tnoUserTime bool', '\tnoUserTime bool\n\tpassivePanel bool\n\tpanelEditing bool');
  window = replacePatch(window, 'func (w *window) ShowInactive() {', `func (w *window) ShowInactive() {
	if w.passivePanel {
		w.panelEditing = false
		w.keepX11Input()
	}`);
  window = replacePatch(window, 'func (w *window) Focus() {', `// With the input hint off, WM_TAKE_FOCUS still advertises a globally
// active client. Leave all other GDK protocols in place.
func (w *window) panelTakeFocus(id uint64, allow bool) {
	protocols := xCardinals(id, "WM_PROTOCOLS")
	take := xatom("WM_TAKE_FOCUS")
	index := slices.Index(protocols, take)
	if allow && index < 0 {
		xAppendAtoms(id, "WM_PROTOCOLS", "ATOM", take)
	} else if !allow && index >= 0 {
		xSetAtoms(id, "WM_PROTOCOLS", "ATOM", slices.Delete(protocols, index, index+1))
	}
}

func (w *window) SetPassivePanel() bool {
	w.passivePanel = w.b.onX11 || w.layer
	if w.b.onX11 && w.panelEditing {
		w.panelEditing = false
		if id := w.xid(); id != 0 {
			w.panelTakeFocus(id, false)
			xSetInput(id, false)
		}
	}
	return w.passivePanel
}

func (w *window) Focus() {
	if w.passivePanel && !w.panelEditing {
		w.panelEditing = true
		if id := w.xid(); id != 0 {
			w.panelTakeFocus(id, true)
			xSetInput(id, true)
		}
	}`);
  window = replacePatch(window, 'return w.opts.Focusable && !(w.trayFlyout()',
    'return w.opts.Focusable && (!w.passivePanel || w.panelEditing) && !(w.trayFlyout()');

  window = replacePatch(window, 'func (w *window) x11Mapped(id uint64) {', `func (w *window) x11Mapped(id uint64) {
	if w.passivePanel && !w.panelEditing {
		w.panelTakeFocus(id, false)
	}`);
  const layerFile = 'internal/linux/layer.go';
  let layer = replacePatch(source(layerFile, '77986e1e3d252772e78a04981b0e40c6e1a4be17cc631f2c01779296eaf015fe'),
    '\tgtkLayerInitForWindow(w.win)', '\tinitRelativeLayerInput()\n\tgtkLayerInitForWindow(w.win)');
  layer = replacePatch(layer, 'layerMode(w.opts.Focusable, take, w.overlay, old, w.b.onKWin)',
    'layerMode(w.opts.Focusable && (!w.passivePanel || take), take, w.overlay, old, w.b.onKWin)');
  layer = replacePatch(layer, `	m := monitorAt(x, y)
	var g gdkRectangle
	gdkMonitorGetGeometry(m, &g)
	gtkLayerSetMonitor(w.win, m)`, `	display := gdkDisplayGetDefault()
	m := monitorAt(x, y)
	var g gdkRectangle
	gdkMonitorGetGeometry(m, &g)
	if surface := w.gdkSurface(); surface == 0 || !gtkWidgetGetMapped(w.win) || gdkDisplayGetMonitorAtSurface(display, surface) != m {
		gtkLayerSetMonitor(w.win, m)
	}`);
  layer = replacePatch(layer, '\t"math"\n', '');
  layer = replacePatch(layer, `	start platform.Rect // the bounds as the button pressed
}

// moveLayer moves or resizes a layer surface after the pointer while the
// button stays down, and reports whether it still does. The pointer's
// coordinates count from the surface, which moves under it: it has gone
// as far as the surface moved, and as the pointer moved in it since the
// press.
func (w *window) moveLayer(x, y float64, state uint32) bool {
	if state&(1<<8) == 0 { // GDK_BUTTON1_MASK
		w.layerMove = nil
		return false
	}
	m, now := w.layerMove, w.layerBounds()
	dx := now.X - m.start.X + int(math.Round(x-w.press.x))
	dy := now.Y - m.start.Y + int(math.Round(y-w.press.y))`, `	start platform.Rect // the bounds as the button pressed
	relative, observer, device, pressSurface ptr
	tick uint32
	dx, dy float64
	lastX, lastY int
	moving, released bool
}

func (w *window) applyLayerMove(dx, dy int) {
	m, now := w.layerMove, w.layerBounds()`);
  layer = replacePatch(layer, '\treturn true\n}\n\n// layerBounds', '}\n\n// layerBounds');
  const flyoutFile = 'internal/linux/flyout.go';
  const flyout = replacePatch(source(flyoutFile, 'fdffc3bdd2ef0dffb0c06daa6ccd70f9b41d52b8288be9ad64d782ee8e233641'),
    `if w.h.ShouldClose() {
		w.Close()
	} else if lost {`, `if w.h.ShouldClose() {
		// GtkPopover::closed runs inside gtk_popover_popdown, which still
		// reads the widget after the signal returns. Unparent it on idle.
		if lost && w.popover {
			gIdleAddFull(-100, cbCloseLater, ptr(w.id), 0)
			return
		}
		w.Close()
	} else if lost {`);
  const relativeSource = readFileSync(new URL('../frontends/dzc-surface/internal/buildinfo/patches/wayland-relative-pointer.go.in', import.meta.url), 'utf8').replaceAll('\r\n', '\n');
  return [[surfaceFile, Buffer.from(surface)], [windowFile, Buffer.from(window)], [flyoutFile, Buffer.from(flyout)], [layerFile, Buffer.from(layer)],
    ['internal/linux/dezirclip_relative_pointer.go', Buffer.from(relativeSource)]];
}

function windowPolicies(source) {
  const file = 'window.go';
  const window = replacePatch(source(file, 'fa874340b0bf1586542e401a5d7e5ada3c1d87d6d010441d115638e52129a630'),
    'func (w *Window) NativeHandle() uintptr { return get(w, platform.Window.Handle) }',
    `func (w *Window) NativeHandle() uintptr { return get(w, platform.Window.Handle) }

// SetLayerMoveEnded observes completed user moves on a Wayland layer surface.
// Programmatic placement and cancellation do not invoke it.
func (w *Window) SetLayerMoveEnded(fn func()) bool {
	return get(w, func(native platform.Window) bool {
		layer, ok := native.(interface{ SetLayerMoveEnded(func()) bool })
		return ok && layer.SetLayerMoveEnded(fn)
	})
}

// SetPassivePanel keeps pointer input from claiming keyboard focus on
// X11, layer-shell and macOS. Editors may still request Focus explicitly.
func (w *Window) SetPassivePanel() bool {
	return get(w, func(native platform.Window) bool {
		panel, ok := native.(interface{ SetPassivePanel() bool })
		return ok && panel.SetPassivePanel()
	})
}

// SetPassivePointer keeps mouse presses from activating an inactive window.
// The window still receives mouse events and can be focused explicitly.
func (w *Window) SetPassivePointer() bool {
	return get(w, func(native platform.Window) bool {
		passive, ok := native.(interface{ SetPassivePointer() })
		if ok {
			passive.SetPassivePointer()
		}
		return ok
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

function disclosureAccessibilityPatch(source) {
  const file = 'ui/form.go';
  const form = replacePatch(source(file, '1cc063938c170b1ac83d1b7b28bbd776c0f403e0b8c278562e754ea0a41ef12d'),
    '\te.labelClicks(label, Element{c: el.c, id: ctrl, gen: e.n(ctrl).gen})', `\t// A disclosure trigger must keep its own activation when it labels its panel.
	if x := e.ext[label.id]; x == nil || x.role != platform.RoleDisclosure {
		e.labelClicks(label, Element{c: el.c, id: ctrl, gen: e.n(ctrl).gen})
	}`);
  return [file, Buffer.from(form)];
}

function linuxFileDialogPatch(source) {
  const file = 'internal/linux/dialog.go';
  let dialog = source(file, 'd78021c9a376db3d341c647564e1eecad5592ee127cf58b1c300bab2900a8a77');
  dialog = replacePatch(dialog, '// ShowOpenDialog shows the file dialog', `func fileDialogParent(parent platform.Window) ptr {
	// GtkFileDialog can export the parent to a portal. Layer-shell surfaces have no xdg_toplevel to export.
	if w, ok := parent.(*window); ok && w != nil && w.layer {
		return 0
	}
	return parentWindow(parent)
}

// ShowOpenDialog shows the file dialog`);
  dialog = replacePatch(dialog, 'start(dlg, parentWindow(parent), cancellable, cbAsyncReady, data)',
    'start(dlg, fileDialogParent(parent), cancellable, cbAsyncReady, data)');
  dialog = replacePatch(dialog, 'gtkFileDialogSave(dlg, parentWindow(parent), cancellable, cbAsyncReady, data)',
    'gtkFileDialogSave(dlg, fileDialogParent(parent), cancellable, cbAsyncReady, data)');
  return [file, Buffer.from(dialog)];
}

// AppKit can still make an NSPanel key on a normal content click with
// becomesKeyOnlyIfNeeded enabled. Gate key acquisition at the panel so a
// press cannot take the destination away before the Go handler runs.
function darwinPanelPatch(source) {
  const file = 'internal/darwin/window.go';
  let window = replacePatch(source(file, '1f5df29e9bfde34a2c48b47905bef8b9840e6a3054788a48a3e58622bcbfeb53'),
    'type window struct {', `type window struct {
	passivePanel, requestingKey bool`);
  window = replacePatch(window, 'func (w *window) Show() {', `func (w *window) SetPassivePanel() bool {
	if !w.opts.Panel || w.opts.Flyout != nil || !w.opts.Focusable {
		return false
	}
	w.passivePanel = true
	send(w.win, "setBecomesKeyOnlyIfNeeded:", 1)
	return true
}

func (w *window) Show() {
	if w.passivePanel && !w.requestingKey {
		w.requestingKey = true
		defer func() { w.requestingKey = false }()
	}`);
  window = replacePatch(window, 'func (w *window) Focus() {', `func (w *window) Focus() {
	if w.passivePanel && !w.requestingKey {
		w.requestingKey = true
		defer func() { w.requestingKey = false }()
	}`);
  window = replacePatch(window, 'return w == nil || w.opts.Focusable',
    `if w != nil && w.passivePanel && !w.requestingKey {
				return sendBool(self, "isKeyWindow")
			}
			return w == nil || w.opts.Focusable`);
  return [file, Buffer.from(window)];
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
  const changes = new Map([windowPolicies(verifiedSource),
    ...windowsPatches(verifiedSource), ...windowsAccessibilityPatches(verifiedSource),
    ...editorPointerPatches(verifiedSource), wheelTimingPatch(verifiedSource),
    ...linuxPatches(verifiedSource), ...shortcutKeyPatches(verifiedSource),
    disclosureAccessibilityPatch(verifiedSource), linuxFileDialogPatch(verifiedSource), darwinPanelPatch(verifiedSource)]);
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
