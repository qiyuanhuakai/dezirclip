#import <Foundation/Foundation.h>
#import <Vision/Vision.h>
#include <string.h>

// The caller owns the returned UTF-8 string. The image stays in memory and is
// never transferred to a subprocess, a file or a remote recognition service.
char *dzc_vision_text(const unsigned char *bytes, size_t length) {
    @autoreleasepool {
        @try {
            if (@available(macOS 13, *)) {
                NSData *image = [NSData dataWithBytesNoCopy:(void *)bytes length:length freeWhenDone:NO];
                VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithData:image options:@{}];
                VNRecognizeTextRequest *request = [VNRecognizeTextRequest new];
                request.recognitionLevel = VNRequestTextRecognitionLevelAccurate;
                request.automaticallyDetectsLanguage = YES;
                request.recognitionLanguages = @[@"zh-Hans", @"zh-Hant", @"en-US"];
                if (![handler performRequests:@[request] error:NULL]) return NULL;
                NSMutableArray<NSString *> *lines = [NSMutableArray array];
                for (VNRecognizedTextObservation *observation in request.results) {
                    NSString *line = [observation topCandidates:1].firstObject.string;
                    if (line.length) [lines addObject:line];
                }
                const char *text = [lines componentsJoinedByString:@"\n"].UTF8String;
                return text ? strdup(text) : NULL;
            }
        } @catch (NSException *exception) {
            return NULL;
        }
    }
    return NULL;
}
