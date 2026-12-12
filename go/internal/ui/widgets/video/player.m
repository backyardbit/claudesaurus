//go:build darwin && skia

#import <AVFoundation/AVFoundation.h>
#import "player.h"

@interface NativeMovie : NSObject
@property(strong) AVPlayer *player;
@property(strong) AVPlayerItemVideoOutput *output;
@end
@implementation NativeMovie
@end

void *movie_open(const char *url) {
 @autoreleasepool {
  NSURL *location = [NSURL URLWithString:[NSString stringWithUTF8String:url]];
  if (!location) return NULL;
  NativeMovie *m = [NativeMovie new];
  AVPlayerItem *item = [AVPlayerItem playerItemWithURL:location];
  m.output = [[AVPlayerItemVideoOutput alloc] initWithPixelBufferAttributes:@{
   (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA)
  }];
  [item addOutput:m.output];
  m.player = [AVPlayer playerWithPlayerItem:item];
  return (__bridge_retained void *)m;
 }
}

void movie_free(void *movie) {
 @autoreleasepool {
  NativeMovie *m = (__bridge_transfer NativeMovie *)movie;
  [m.player pause];
  [m.player replaceCurrentItemWithPlayerItem:nil];
 }
}

void movie_play(void *movie, int play) {
 @autoreleasepool {
  AVPlayer *player = ((__bridge NativeMovie *)movie).player;
  if (play) [player play]; else [player pause];
 }
}
void movie_seek(void *movie,double seconds) {
 @autoreleasepool {
  [((__bridge NativeMovie *)movie).player seekToTime:CMTimeMakeWithSeconds(seconds,600)
    toleranceBefore:kCMTimeZero toleranceAfter:kCMTimeZero];
 }
}
void movie_mute(void *movie,int muted) {
 ((__bridge NativeMovie *)movie).player.muted = muted;
}
movie_info movie_read(void *movie) {
 @autoreleasepool {
  AVPlayer *p = ((__bridge NativeMovie *)movie).player;
  AVPlayerItem *item = p.currentItem;
  CGSize size = item.presentationSize;
  return (movie_info){(int)item.status,(int)size.width,(int)size.height,
    CMTimeGetSeconds(p.currentTime), CMTimeGetSeconds(item.duration)};
 }
}
int movie_copy(void *movie,unsigned char *dst,int w,int h) {
 @autoreleasepool {
  NativeMovie *m = (__bridge NativeMovie *)movie;
  CMTime now = m.player.currentTime;
  if (![m.output hasNewPixelBufferForItemTime:now]) return 0;
  CVPixelBufferRef frame = [m.output copyPixelBufferForItemTime:now itemTimeForDisplay:nil];
  if (!frame) return 0;
  int copied = 0;
  if (CVPixelBufferGetWidth(frame)==w && CVPixelBufferGetHeight(frame)==h &&
      CVPixelBufferLockBaseAddress(frame,kCVPixelBufferLock_ReadOnly)==kCVReturnSuccess) {
   unsigned char *src = CVPixelBufferGetBaseAddress(frame);
   size_t stride = CVPixelBufferGetBytesPerRow(frame);
   for (int y=0; y<h; y++) memcpy(dst+(size_t)y*w*4,src+y*stride,w*4);
   CVPixelBufferUnlockBaseAddress(frame,kCVPixelBufferLock_ReadOnly);
   copied = 1;
  }
  CVPixelBufferRelease(frame);
  return copied;
 }
}
