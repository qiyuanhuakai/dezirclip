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
