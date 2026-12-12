// Chromium 158's Graphite path. Used only by shim.cpp in the graphite build.
#include "include/gpu/graphite/Context.h"
#include "include/gpu/graphite/ContextOptions.h"
#include "include/gpu/graphite/Recorder.h"
#include "include/gpu/graphite/Recording.h"
#include "include/gpu/graphite/Surface.h"
#include "include/gpu/graphite/dawn/DawnBackendContext.h"
#include "dawn/dawn_proc.h"
#include "dawn/native/DawnNative.h"

namespace graphite = skgpu::graphite;

static std::unique_ptr<graphite::Context> make_context() {
  auto procs = dawn::native::GetProcs();
  dawnProcSetProcs(&procs);
  using I = wgpu::InstanceFeatureName;
  const I instance_features[] = {I::MultipleDevicesPerAdapter, I::TimedWaitAny};
  wgpu::InstanceDescriptor desc;
  desc.requiredFeatures = instance_features;
  desc.requiredFeatureCount = std::size(instance_features);
  const char* unsafe[] = {"allow_unsafe_apis"};
  wgpu::DawnTogglesDescriptor instance_toggles;
  instance_toggles.enabledToggles = unsafe;
  instance_toggles.enabledToggleCount = 1;
  desc.nextInChain = &instance_toggles;
  static dawn::native::Instance instance(&desc);
  wgpu::RequestAdapterOptions request;
  request.backendType = wgpu::BackendType::Metal;
  auto adapters = instance.EnumerateAdapters(&request);
  if (adapters.empty()) return nullptr;
  wgpu::Adapter adapter = adapters.front().Get();

  // gpu/command_buffer/service/dawn_context_provider.cc (macOS release defaults).
  using F = wgpu::FeatureName;
  std::vector<F> features{F::DawnInternalUsages, F::ImplicitDeviceSynchronization};
  for (auto feature : {F::BGRA8UnormStorage, F::BufferMapExtendedUsages,
                       F::DawnAllowUndefinedLoadStoreOp, F::DawnMultiPlanarFormats,
                       F::DualSourceBlending, F::FramebufferFetch,
                       F::MultiPlanarFormatExtendedUsages, F::MultiPlanarFormatNv16,
                       F::MultiPlanarFormatNv24, F::MultiPlanarFormatP010,
                       F::MultiPlanarFormatP210, F::MultiPlanarFormatP410,
                       F::MultiPlanarFormatNv12a, F::MultiPlanarRenderTargets,
                       F::Unorm16TextureFormats, F::SharedTextureMemoryIOSurface,
                       F::SharedFenceMTLSharedEvent, F::RenderPassRenderArea, F::TransientAttachments,
                       F::DawnTexelCopyBufferRowAlignment, F::FlexibleTextureViews}) {
    if (adapter.HasFeature(feature)) {
      features.push_back(feature);
    }
  }
  if (adapter.HasFeature(F::MSAARenderToSingleSampled)) {
    features.push_back(F::MSAARenderToSingleSampled);
  } else if (adapter.HasFeature(F::DawnLoadResolveTexture)) {
    features.push_back(F::DawnLoadResolveTexture);
    if (adapter.HasFeature(F::DawnPartialLoadResolveTexture)) {
      features.push_back(F::DawnPartialLoadResolveTexture);
    }
  }
  const char* enabled[] = {"skip_validation", "auto_map_backend_buffer", "disable_robustness",
                            "disable_lazy_clear_for_mapped_at_creation_buffer", "dump_shaders_on_failure"};
  const char* disabled[] = {"use_user_defined_labels_in_backend"};
  wgpu::DawnTogglesDescriptor toggles;
  toggles.enabledToggles = enabled;
  toggles.enabledToggleCount = std::size(enabled);
  toggles.disabledToggles = disabled;
  toggles.disabledToggleCount = std::size(disabled);
  wgpu::DeviceDescriptor device_desc;
  device_desc.nextInChain = &toggles;
  device_desc.requiredFeatures = features.data();
  device_desc.requiredFeatureCount = features.size();
  auto device = adapter.CreateDevice(&device_desc);
  if (!device) return nullptr;
  graphite::DawnBackendContext backend{wgpu::Instance(instance.Get()), device, device.GetQueue()};
  graphite::ContextOptions options;
  options.fRequireOrderedRecordings = true;
  options.fSetBackendLabels = true;
  options.fGpuBudgetInBytes = 96 << 20;
  options.fGlyphCacheTextureMaximumBytes = 8 << 20;
  return graphite::ContextFactory::MakeDawn(backend, options);
}

static bool read_graphite(graphite::Context* context, graphite::Recorder* recorder,
                          SkSurface* surface, const SkImageInfo& info, void* rgba, int first = 0, int rows = -1) {
  // Finish the recording before requesting the read. Dawn may pad each row.
  auto recording = recorder->snap();
  graphite::InsertRecordingInfo insert;
  insert.fRecording = recording.get();
  if (!recording || !context->insertRecording(insert)) return false;
  using Result = std::unique_ptr<const SkImage::AsyncReadResult>;
  Result pixels;
  context->asyncRescaleAndReadPixels(surface, info, info.bounds(), SkImage::RescaleGamma::kSrc,
      SkImage::RescaleMode::kNearest, [](void* p, Result result) {
        *static_cast<Result*>(p) = std::move(result);
      }, &pixels);
  if (!context->submit(graphite::SyncToCpu::kYes) || !pixels) return false;
  const size_t stride = info.minRowBytes();
  if (rows < 0) rows = info.height();
  for (int y = 0; y < rows; ++y) {
    memcpy(static_cast<char*>(rgba) + y * stride,
           static_cast<const char*>(pixels->data(0)) + (first + y) * pixels->rowBytes(0), stride);
  }
  return true;
}
