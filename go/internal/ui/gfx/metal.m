#import <Metal/Metal.h>

// The default Metal device and a command queue for it, retained for the caller (Skia takes them as
// opaque handles, so the C++ side needs no Objective-C).
int nui_metal_device(const void** device, const void** queue) {
  id<MTLDevice> d = MTLCreateSystemDefaultDevice();
  if (!d) return 0;
  id<MTLCommandQueue> q = [d newCommandQueue];
  *device = (__bridge_retained const void*)d;
  *queue = (__bridge_retained const void*)q;
  return 1;
}
