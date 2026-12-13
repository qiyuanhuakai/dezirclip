// An isolated AppKit paste target for the Universal bundle test. It never
// inspects other applications or the pasteboard. Only actual edits are saved.
import AppKit

final class ProbeView: NSTextView {
    override func didChangeText() {
        super.didChangeText()
        do {
            try string.write(toFile: CommandLine.arguments[1], atomically: true, encoding: .utf8)
        } catch {
            fatalError("Unable to record the paste result")
        }
    }
}

let app = NSApplication.shared
app.setActivationPolicy(.regular)
let menu = NSMenu()
let applicationMenu = NSMenuItem()
applicationMenu.submenu = NSMenu()
menu.addItem(applicationMenu)
let edit = NSMenu(title: "Edit")
let editItem = NSMenuItem()
editItem.submenu = edit
menu.addItem(editItem)
edit.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
app.mainMenu = menu
let window = NSWindow(contentRect: NSRect(x: 32, y: 32, width: 420, height: 160),
                      styleMask: [.titled], backing: .buffered, defer: false)
let editor = ProbeView(frame: window.contentView!.bounds)
editor.isRichText = false
window.contentView = editor
window.makeKeyAndOrderFront(nil)
window.makeFirstResponder(editor)
if #available(macOS 14, *) { app.activate() }
app.run()
