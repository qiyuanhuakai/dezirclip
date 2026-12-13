#import <AVFAudio/AVFAudio.h>

// Called only by the short-lived cue worker. Keep the player alive for the
// length of the in-memory clip without blocking AppKit or the clipboard pump.
void dzc_play_wave(const void *bytes, size_t length) {
    @autoreleasepool {
        NSData *wave = [NSData dataWithBytes:bytes length:length];
        AVAudioPlayer *player = [[AVAudioPlayer alloc] initWithData:wave error:nil];
        if ([player play]) {
            [NSThread sleepForTimeInterval:MIN(player.duration + 0.03, 0.5)];
            [player stop];
        }
    }
}
