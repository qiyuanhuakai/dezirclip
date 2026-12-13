#import <AppKit/AppKit.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <unistd.h>
#include <string.h>

static char *jsonCopy(id value) {
    NSData *data = [NSJSONSerialization dataWithJSONObject:value options:0 error:NULL];
    return data ? strndup(data.bytes, data.length) : NULL;
}

// Never pass a path provided by history into NSWorkspace. Resolve a local,
// installed bundle by identifier using Launch Services.
static BOOL localApplication(NSURL *url) {
    NSNumber *local = nil;
    return url.isFileURL && [url.pathExtension.lowercaseString isEqualToString:@"app"]
        && [url getResourceValue:&local forKey:NSURLVolumeIsLocalKey error:NULL] && local.boolValue;
}

char *dzc_front_application(void) {
    @autoreleasepool {
        @try {
            NSRunningApplication *app = NSWorkspace.sharedWorkspace.frontmostApplication;
            if (!app || app.processIdentifier <= 1 || app.processIdentifier == getppid() ||
                app.processIdentifier == getpid() || !app.localizedName.length || !app.bundleIdentifier.length) return NULL;
            return jsonCopy(@[app.localizedName, app.bundleIdentifier]);
        } @catch (NSException *exception) { return NULL; }
    }
}

char *dzc_source_icon(const char *identifier) {
    @autoreleasepool {
        @try {
            NSWorkspace *workspace = NSWorkspace.sharedWorkspace;
            NSString *bundle = [NSString stringWithUTF8String:identifier];
            NSURL *url = [workspace URLForApplicationWithBundleIdentifier:bundle];
            if (!localApplication(url)) return NULL;
            NSImage *icon = [workspace iconForFile:url.path];
            if (!icon) return NULL;
            NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
                pixelsWide:64 pixelsHigh:64 bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO
                colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
            NSGraphicsContext *context = [NSGraphicsContext graphicsContextWithBitmapImageRep:bitmap];
            if (!context) return NULL;
            [NSGraphicsContext saveGraphicsState];
            @try {
                NSGraphicsContext.currentContext = context;
                [icon drawInRect:NSMakeRect(0,0,64,64) fromRect:NSZeroRect operation:NSCompositingOperationCopy fraction:1];
            } @finally {
                [NSGraphicsContext restoreGraphicsState];
            }
            NSData *png = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
            NSString *result = [png base64EncodedStringWithOptions:0];
            return result.length ? strdup(result.UTF8String) : NULL;
        } @catch (NSException *exception) { return NULL; }
    }
}

static NSString *appName(NSURL *url) {
    return [NSFileManager.defaultManager displayNameAtPath:url.path].stringByDeletingPathExtension;
}

char *dzc_application_catalog(bool defaults) {
    @autoreleasepool {
        @try {
            if (@available(macOS 12, *)) {
                NSWorkspace *workspace = NSWorkspace.sharedWorkspace;
                NSMutableDictionary *chosen = [NSMutableDictionary dictionary];
                NSMutableDictionary *installed = [NSMutableDictionary dictionary];
                NSDictionary *types = @{@"text":UTTypePlainText, @"code":UTTypeSourceCode,
                    @"image":UTTypePNG, @"rich_text":UTTypeHTML, @"video":UTTypeMPEG4Movie, @"url":UTTypeURL};
                for (NSString *kind in types) {
                    BOOL web = [kind isEqualToString:@"url"];
                    NSURL *example = [NSURL URLWithString:@"https://example.invalid/"];
                    if (defaults) {
                        NSURL *url = web ? [workspace URLForApplicationToOpenURL:example]
                            : [workspace URLForApplicationToOpenContentType:types[kind]];
                        if (localApplication(url)) chosen[kind] = appName(url);
                    } else {
                        NSArray *urls = web ? [workspace URLsForApplicationsToOpenURL:example]
                            : [workspace URLsForApplicationsToOpenContentType:types[kind]];
                        for (NSURL *url in urls) {
                            if (!localApplication(url)) continue;
                            NSString *bundle = [NSBundle bundleWithURL:url].bundleIdentifier;
                            if (bundle.length && ![bundle isEqualToString:@"io.github.qiyuanhuakai.dezirclip.mygo"]) {
                                installed[bundle] = @{@"name":appName(url), @"path":bundle};
                            }
                        }
                    }
                }
                return defaults ? jsonCopy(chosen) : jsonCopy(installed.allValues);
            }
        } @catch (NSException *exception) { return NULL; }
    }
    return NULL;
}

#import <ApplicationServices/ApplicationServices.h>

static id attribute(AXUIElementRef node, CFStringRef key) {
    CFTypeRef value = NULL;
    if (!node || AXUIElementCopyAttributeValue(node,key,&value) != kAXErrorSuccess) return nil;
    return CFBridgingRelease(value);
}

bool dzc_paste_bundle(pid_t pid, uint8_t *buffer, size_t size) {
    @autoreleasepool {
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        return [app.bundleIdentifier getCString:(char *)buffer maxLength:size encoding:NSUTF8StringEncoding];
    }
}

bool dzc_ax_can_insert(pid_t pid) {
    @autoreleasepool {
        if (!AXIsProcessTrusted() || NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != pid) return false;
        id app = CFBridgingRelease(AXUIElementCreateApplication(pid));
        if (!app) return false;
        AXUIElementSetMessagingTimeout((__bridge AXUIElementRef)app, 0.3);
        id field = attribute((__bridge AXUIElementRef)app, kAXFocusedUIElementAttribute);
        Boolean writable = false;
        return field && AXUIElementIsAttributeSettable((__bridge AXUIElementRef)field, kAXSelectedTextAttribute, &writable) == kAXErrorSuccess && writable;
    }
}

// Operate on the captured external app only. Never traverse arbitrary windows
// or choose a translated menu label that could refer to a different command.
bool dzc_ax_paste(pid_t pid, const uint8_t *bytes, size_t length, bool probe) {
    @autoreleasepool {
        if (!AXIsProcessTrusted() || NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != pid) return false;
        id app = CFBridgingRelease(AXUIElementCreateApplication(pid));
        AXUIElementRef root = (__bridge AXUIElementRef)app;
        if (!root) return false;
        AXUIElementSetMessagingTimeout(root, 0.3);
        if (bytes) {
            if (probe) return false;
            id field = attribute(root, kAXFocusedUIElementAttribute);
            NSString *text = [[NSString alloc] initWithBytes:bytes length:length encoding:NSUTF8StringEncoding];
            if (!field || !text || NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != pid) return false;
            return AXUIElementSetAttributeValue((__bridge AXUIElementRef)field,kAXSelectedTextAttribute,(__bridge CFStringRef)text)==kAXErrorSuccess;
        }
        id bar = attribute(root,kAXMenuBarAttribute);
        for (id top in attribute((__bridge AXUIElementRef)bar,kAXChildrenAttribute)) {
            for (id menu in attribute((__bridge AXUIElementRef)top,kAXChildrenAttribute)) {
                for (id item in attribute((__bridge AXUIElementRef)menu,kAXChildrenAttribute)) {
                    AXUIElementRef entry = (__bridge AXUIElementRef)item;
                    NSString *key = attribute(entry,kAXMenuItemCmdCharAttribute);
                    NSNumber *mods = attribute(entry,kAXMenuItemCmdModifiersAttribute);
                    if (![[key lowercaseString] isEqualToString:@"v"] || !mods || mods.intValue!=0) continue;
                    // An empty clipboard may disable Paste before the write.
                    // Check enabled state only on the actual dispatch.
                    if (probe) return NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier == pid;
                    if (![attribute(entry,kAXEnabledAttribute) boolValue]) continue;
                    if (NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier != pid) return false;
                    return AXUIElementPerformAction(entry,kAXPressAction)==kAXErrorSuccess;
                }
            }
        }
        return false;
    }
}
