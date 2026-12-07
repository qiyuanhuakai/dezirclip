"""Physical input and pointer verification on private X11 displays."""
import ctypes
import time


class X11Input:
    def __init__(self):
        self.x11 = ctypes.CDLL("libX11.so.6")
        self.xtest = ctypes.CDLL("libXtst.so.6")
        pointer, xid = ctypes.c_void_p, ctypes.c_ulong
        self.x11.XOpenDisplay.argtypes, self.x11.XOpenDisplay.restype = [ctypes.c_char_p], pointer
        self.x11.XDefaultRootWindow.argtypes, self.x11.XDefaultRootWindow.restype = [pointer], xid
        xid_ref, int_ref = ctypes.POINTER(xid), ctypes.POINTER(ctypes.c_int)
        self.x11.XGetInputFocus.argtypes = [pointer, xid_ref, int_ref]
        self.x11.XQueryPointer.argtypes = [pointer, xid, xid_ref, xid_ref, int_ref, int_ref, int_ref, int_ref,
                                         ctypes.POINTER(ctypes.c_uint)]
        self.x11.XKeysymToKeycode.argtypes = [pointer, xid]
        self.x11.XSync.argtypes = [pointer, ctypes.c_int]
        self.x11.XCloseDisplay.argtypes = [pointer]
        self.xtest.XTestFakeMotionEvent.argtypes = [pointer, ctypes.c_int, ctypes.c_int, ctypes.c_int, xid]
        self.xtest.XTestFakeButtonEvent.argtypes = [pointer, ctypes.c_uint, ctypes.c_int, xid]
        self.xtest.XTestFakeKeyEvent.argtypes = [pointer, ctypes.c_uint, ctypes.c_int, xid]
        self.display = self.x11.XOpenDisplay(None)
        if not self.display:
            raise ValueError("Could not open the private X11 display")

    def move(self, x, y):
        if not self.xtest.XTestFakeMotionEvent(self.display, -1, x, y, 0):
            raise ValueError("Could not move the private X11 pointer")
        self.x11.XSync(self.display, False)

    def click_at_pointer(self, button=1):
        if not (self.xtest.XTestFakeButtonEvent(self.display, button, 1, 0)
                and self.xtest.XTestFakeButtonEvent(self.display, button, 0, 0)):
            raise ValueError("Could not send an X11 click")
        self.x11.XSync(self.display, False)

    def click(self, x, y, button=1):
        self.move(x, y)
        self.click_at_pointer(button)

    def pointer_windows(self):
        ancestry = [self.x11.XDefaultRootWindow(self.display)]
        for _ in range(32):
            root, child = ctypes.c_ulong(), ctypes.c_ulong()
            root_x, root_y, window_x, window_y = (ctypes.c_int() for _ in range(4))
            mask = ctypes.c_uint()
            if not self.x11.XQueryPointer(self.display, ancestry[-1], ctypes.byref(root), ctypes.byref(child),
                                          ctypes.byref(root_x), ctypes.byref(root_y), ctypes.byref(window_x),
                                          ctypes.byref(window_y), ctypes.byref(mask)):
                raise ValueError("Could not query the window under the private X11 pointer")
            if not child.value:
                return ancestry
            ancestry.append(child.value)
        raise ValueError("The private X11 pointer window hierarchy is too deep")

    def focus(self):
        window, revert = ctypes.c_ulong(), ctypes.c_int()
        self.x11.XGetInputFocus(self.display, ctypes.byref(window), ctypes.byref(revert))
        return window.value

    def key(self, keysym, *, hold=0):
        code = self.x11.XKeysymToKeycode(self.display, keysym)
        if not (code and self.xtest.XTestFakeKeyEvent(self.display, code, 1, 0)):
            raise ValueError(f"Could not send X11 key {keysym:#x}")
        if hold:
            self.x11.XSync(self.display, False)
            time.sleep(hold)
        if not self.xtest.XTestFakeKeyEvent(self.display, code, 0, 0):
            raise ValueError(f"Could not send X11 key {keysym:#x}")
        self.x11.XSync(self.display, False)

    def escape(self):
        self.key(0xFF1B)

    def close(self):
        self.x11.XCloseDisplay(self.display)
