//! macOS `objc2-metal` compute backend executing `shaders/Raster.metal` for `StripScene`.

use std::ffi::c_void;
use std::fmt;
use std::ptr::NonNull;

use objc2::rc::Retained;
use objc2::runtime::ProtocolObject;
use objc2_foundation::NSString;
use objc2_metal::{
    MTLBuffer, MTLCommandBuffer, MTLCommandBufferStatus, MTLCommandEncoder, MTLCommandQueue, MTLComputeCommandEncoder, MTLComputePipelineState,
    MTLCreateSystemDefaultDevice, MTLDataType, MTLDevice, MTLFunctionConstantValues, MTLLibrary, MTLOrigin, MTLPixelFormat, MTLRegion, MTLResourceOptions,
    MTLSamplerAddressMode, MTLSamplerDescriptor, MTLSamplerMinMagFilter, MTLSamplerMipFilter, MTLSamplerState, MTLSize, MTLTexture, MTLTextureDescriptor,
    MTLTextureUsage,
};

use crate::raster::encode::{EncodeScratch, prepare_encode, write_encode};
use crate::raster::strip_scene::StripScene;
use crate::raster::{Cmd8, Seg4};

const RASTER_METAL_SRC: &str = include_str!("shaders/Raster.metal");
const MAX_TEXTURE_DIM: u32 = 16384;

/// Errors returned by [`MetalRasterizer`] during Metal device/pipeline initialization or rasterization.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum MetalError {
    DeviceUnavailable,
    CommandQueueUnavailable,
    CompileLibrary { detail: String },
    EmptyBufferAlloc,
    TargetExceedsMaxDimension { width: u32, height: u32, max: u32 },
    RowStrideOverflow { width: u32 },
    ByteSizeOverflow { width: u32, height: u32 },
    CommandBufferUnavailable,
    ComputeEncoderUnavailable,
    CommandBufferFailed { detail: String },
    MissingFunction { name: String },
    BuildPipeline { name: String, detail: String },
    SpecializeFine { features: usize, detail: String },
    BuildFinePipeline { features: usize, detail: String },
    SamplerStateUnavailable,
    BlankTextureUnavailable,
    TargetTextureAlloc { width: u32, height: u32 },
    BufferSizeOverflow { needed: usize },
    BufferAlloc { bytes: usize },
}

impl MetalError {
    fn compile_library(err: impl fmt::Display) -> Self {
        Self::CompileLibrary { detail: err.to_string() }
    }

    fn build_pipeline(name: &str, err: impl fmt::Display) -> Self {
        Self::BuildPipeline {
            name: name.to_owned(),
            detail: err.to_string(),
        }
    }

    fn specialize_fine(features: usize, err: impl fmt::Display) -> Self {
        Self::SpecializeFine {
            features,
            detail: err.to_string(),
        }
    }

    fn build_fine_pipeline(features: usize, err: impl fmt::Display) -> Self {
        Self::BuildFinePipeline {
            features,
            detail: err.to_string(),
        }
    }
}

impl fmt::Display for MetalError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::DeviceUnavailable => f.write_str("Metal device unavailable"),
            Self::CommandQueueUnavailable => f.write_str("failed to create Metal command queue"),
            Self::CompileLibrary { detail } => write!(f, "failed to compile Raster.metal: {detail}"),
            Self::EmptyBufferAlloc => f.write_str("failed to allocate empty Metal buffer"),
            Self::TargetExceedsMaxDimension { width, height, max } => {
                write!(f, "raster target {width}x{height} exceeds Metal max texture dimension {max}")
            }
            Self::RowStrideOverflow { width } => write!(f, "raster target width {width} overflows row stride"),
            Self::ByteSizeOverflow { width, height } => write!(f, "raster target {width}x{height} overflows byte size"),
            Self::CommandBufferUnavailable => f.write_str("failed to create Metal command buffer"),
            Self::ComputeEncoderUnavailable => f.write_str("failed to create compute encoder"),
            Self::CommandBufferFailed { detail } => write!(f, "Metal raster command buffer failed: {detail}"),
            Self::MissingFunction { name } => write!(f, "Metal function `{name}` not found in Raster.metal"),
            Self::BuildPipeline { name, detail } => write!(f, "failed to build pipeline `{name}`: {detail}"),
            Self::SpecializeFine { features, detail } => write!(f, "failed to specialize `fine` (features={features}): {detail}"),
            Self::BuildFinePipeline { features, detail } => write!(f, "failed to build `fine` pipeline (features={features}): {detail}"),
            Self::SamplerStateUnavailable => f.write_str("failed to create Metal sampler state"),
            Self::BlankTextureUnavailable => f.write_str("failed to create blank Metal texture"),
            Self::TargetTextureAlloc { width, height } => write!(f, "failed to create {width}x{height} Metal target texture"),
            Self::BufferSizeOverflow { needed } => write!(f, "Metal buffer size {needed} overflows usize"),
            Self::BufferAlloc { bytes } => write!(f, "failed to allocate {bytes}-byte Metal buffer"),
        }
    }
}

impl std::error::Error for MetalError {}

#[repr(C)]
#[derive(Clone, Copy)]
struct FineInfo {
    width: u32,
    height: u32,
    flags: u32,
    pad: u32,
    clear_color: [f32; 4],
}

/// Reusable Metal compute rasterizer for `StripScene`.
///
/// Keeps compiled `Raster.metal` pipelines, shared `MTLBuffer` staging pools, and the target
/// `RGBA8Unorm` texture across frames so steady-state panning/zooming allocates no GPU objects.
pub struct MetalRasterizer {
    device: Retained<ProtocolObject<dyn MTLDevice>>,
    queue: Retained<ProtocolObject<dyn MTLCommandQueue>>,
    library: Retained<ProtocolObject<dyn MTLLibrary>>,
    fill_tex: Retained<ProtocolObject<dyn MTLComputePipelineState>>,
    clear_tex: Retained<ProtocolObject<dyn MTLComputePipelineState>>,
    fine_pipelines: [Option<Retained<ProtocolObject<dyn MTLComputePipelineState>>>; 16],
    linear_sampler: Retained<ProtocolObject<dyn MTLSamplerState>>,
    nearest_sampler: Retained<ProtocolObject<dyn MTLSamplerState>>,
    mip_sampler: Retained<ProtocolObject<dyn MTLSamplerState>>,
    blank_tex: Retained<ProtocolObject<dyn MTLTexture>>,
    blank_mask: Retained<ProtocolObject<dyn MTLTexture>>,
    empty_buf: Retained<ProtocolObject<dyn MTLBuffer>>,
    tiles_buf: Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    cmds_buf: Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    pieces_buf: Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    cross_buf: Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    draws_buf: Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    ramps_buf: Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    target_tex: Option<Retained<ProtocolObject<dyn MTLTexture>>>,
    target_size: (u32, u32),
    scratch: EncodeScratch,
}

impl MetalRasterizer {
    pub fn new() -> Result<Self, MetalError> {
        let device = MTLCreateSystemDefaultDevice().ok_or(MetalError::DeviceUnavailable)?;
        let queue = device.newCommandQueue().ok_or(MetalError::CommandQueueUnavailable)?;
        let src = NSString::from_str(RASTER_METAL_SRC);
        let library = device.newLibraryWithSource_options_error(&src, None).map_err(MetalError::compile_library)?;

        let fill_tex = make_simple_pipeline(&device, &library, "fillTex")?;
        let clear_tex = make_simple_pipeline(&device, &library, "clearTex")?;

        let linear_sampler = make_sampler(&device, MTLSamplerMinMagFilter::Linear, MTLSamplerMipFilter::NotMipmapped)?;
        let nearest_sampler = make_sampler(&device, MTLSamplerMinMagFilter::Nearest, MTLSamplerMipFilter::NotMipmapped)?;
        let mip_sampler = make_sampler(&device, MTLSamplerMinMagFilter::Linear, MTLSamplerMipFilter::Linear)?;

        let blank_tex = make_blank_texture(&device, MTLPixelFormat::RGBA8Unorm)?;
        let blank_mask = make_blank_texture(&device, MTLPixelFormat::R8Unorm)?;
        let empty_buf = device
            .newBufferWithLength_options(64, MTLResourceOptions::StorageModeShared)
            .ok_or(MetalError::EmptyBufferAlloc)?;

        Ok(Self {
            device,
            queue,
            library,
            fill_tex,
            clear_tex,
            fine_pipelines: std::array::from_fn(|_| None),
            linear_sampler,
            nearest_sampler,
            mip_sampler,
            blank_tex,
            blank_mask,
            empty_buf,
            tiles_buf: None,
            cmds_buf: None,
            pieces_buf: None,
            cross_buf: None,
            draws_buf: None,
            ramps_buf: None,
            target_tex: None,
            target_size: (0, 0),
            scratch: EncodeScratch::default(),
        })
    }

    /// Rasterizes `scene` into `width x height` pixels and copies premultiplied BGRA bytes into `out_bgra`.
    pub fn rasterize_bgra(&mut self, scene: &StripScene, width: u32, height: u32, out_bgra: &mut Vec<u8>) -> Result<(), MetalError> {
        objc2::rc::autoreleasepool(|_| self.rasterize_bgra_inner(scene, width, height, out_bgra))
    }

    fn rasterize_bgra_inner(&mut self, scene: &StripScene, width: u32, height: u32, out_bgra: &mut Vec<u8>) -> Result<(), MetalError> {
        if width == 0 || height == 0 {
            out_bgra.clear();
            return Ok(());
        }
        if width > MAX_TEXTURE_DIM || height > MAX_TEXTURE_DIM {
            return Err(MetalError::TargetExceedsMaxDimension {
                width,
                height,
                max: MAX_TEXTURE_DIM,
            });
        }
        let bytes_per_row = (width as usize).checked_mul(4).ok_or(MetalError::RowStrideOverflow { width })?;
        let total_bytes = bytes_per_row
            .checked_mul(height as usize)
            .ok_or(MetalError::ByteSizeOverflow { width, height })?;

        let target = ensure_target_texture(&self.device, &mut self.target_tex, &mut self.target_size, width, height)?;
        let cols = (width as usize).div_ceil(16);
        let rows = (height as usize).div_ceil(16);
        let total_tiles = cols * rows;
        let ncmd = scene.cmd_tile.len();

        let cmd_buf = self.queue.commandBuffer().ok_or(MetalError::CommandBufferUnavailable)?;

        let has_clear = scene.scalars.has_clear_color != 0;
        let clear_rgba = seg4_to_array(scene.scalars.clear_color);

        if ncmd == 0 {
            let enc = cmd_buf.computeCommandEncoder().ok_or(MetalError::ComputeEncoderUnavailable)?;
            if has_clear {
                encode_fill_tex(&enc, &self.fill_tex, &target, width, height, clear_rgba);
            } else {
                encode_clear_tex(&enc, &self.clear_tex, &target, width, height);
            }
            enc.endEncoding();
        } else {
            let plan = prepare_encode(&mut self.scratch, scene, cols);
            let tiles_bytes = (plan.used.max(1)) * 16;
            let cmds_bytes = (plan.ncmd_kept.max(1)) * 32;

            let tiles_buf = ensure_shared_buffer(&self.device, &mut self.tiles_buf, tiles_bytes)?;
            let cmds_buf = ensure_shared_buffer(&self.device, &mut self.cmds_buf, cmds_bytes)?;

            if plan.used > 0 {
                // SAFETY: `tiles_buf` and `cmds_buf` are StorageModeShared with capacity >= plan sizes.
                unsafe {
                    let tp = tiles_buf.contents().as_ptr().cast::<[i32; 4]>();
                    let sp = cmds_buf.contents().as_ptr().cast::<Cmd8>();
                    write_encode(&mut self.scratch, scene, tp, sp);
                }
            }

            let pieces_buf = upload_slice(&self.device, &mut self.pieces_buf, &self.empty_buf, &scene.pieces)?;
            let cross_buf = upload_slice(&self.device, &mut self.cross_buf, &self.empty_buf, &scene.cross)?;
            let draws_buf = upload_slice(&self.device, &mut self.draws_buf, &self.empty_buf, &scene.draws)?;
            let ramps_buf = upload_slice(&self.device, &mut self.ramps_buf, &self.empty_buf, &scene.ramps)?;

            let feature_idx = (scene.scalars.features as usize) & 0xF;
            let fine_pso = get_or_build_fine(&self.device, &self.library, &mut self.fine_pipelines, feature_idx)?;

            let enc = cmd_buf.computeCommandEncoder().ok_or(MetalError::ComputeEncoderUnavailable)?;

            if has_clear {
                if plan.used < total_tiles {
                    encode_fill_tex(&enc, &self.fill_tex, &target, width, height, clear_rgba);
                }
            } else {
                encode_clear_tex(&enc, &self.clear_tex, &target, width, height);
            }

            if plan.used > 0 {
                enc.setComputePipelineState(&fine_pso);
                unsafe {
                    enc.setTexture_atIndex(Some(&*target), 0);
                    for slot in 2..18 {
                        enc.setTexture_atIndex(Some(&*self.blank_tex), slot);
                    }
                    enc.setTexture_atIndex(Some(&*self.blank_mask), 18);

                    enc.setBuffer_offset_atIndex(Some(&*tiles_buf), 0, 0);
                    enc.setBuffer_offset_atIndex(Some(&*cmds_buf), 0, 1);
                    enc.setBuffer_offset_atIndex(Some(&*pieces_buf), 0, 2);
                    enc.setBuffer_offset_atIndex(Some(&*cross_buf), 0, 3);
                    enc.setBuffer_offset_atIndex(Some(&*draws_buf), 0, 4);
                    enc.setBuffer_offset_atIndex(Some(&*ramps_buf), 0, 5);

                    let info = FineInfo {
                        width,
                        height,
                        flags: u32::from(has_clear),
                        pad: 0,
                        clear_color: clear_rgba,
                    };
                    let info_ptr = NonNull::new((&raw const info).cast::<c_void>().cast_mut()).expect("non-null stack ptr");
                    enc.setBytes_length_atIndex(info_ptr, size_of::<FineInfo>(), 6);

                    enc.setSamplerState_atIndex(Some(&*self.linear_sampler), 0);
                    enc.setSamplerState_atIndex(Some(&*self.nearest_sampler), 1);
                    enc.setSamplerState_atIndex(Some(&*self.mip_sampler), 2);
                }

                let grid = MTLSize {
                    width: plan.used,
                    height: 1,
                    depth: 1,
                };
                let tg = MTLSize {
                    width: 16,
                    height: 16,
                    depth: 1,
                };
                enc.dispatchThreadgroups_threadsPerThreadgroup(grid, tg);
            }
            enc.endEncoding();
        }

        cmd_buf.commit();
        cmd_buf.waitUntilCompleted();
        if cmd_buf.status() == MTLCommandBufferStatus::Error {
            let detail = cmd_buf.error().map(|e| e.to_string()).unwrap_or_else(|| "unknown GPU error".to_owned());
            return Err(MetalError::CommandBufferFailed { detail });
        }

        out_bgra.resize(total_bytes, 0);
        let region = MTLRegion {
            origin: MTLOrigin { x: 0, y: 0, z: 0 },
            size: MTLSize {
                width: width as usize,
                height: height as usize,
                depth: 1,
            },
        };
        if let Some(dst_ptr) = NonNull::new(out_bgra.as_mut_ptr().cast::<c_void>()) {
            // SAFETY: `out_bgra` has length `bytes_per_row * height`, matching `region`.
            unsafe {
                target.getBytes_bytesPerRow_fromRegion_mipmapLevel(dst_ptr, bytes_per_row, region, 0);
            }
        }
        Ok(())
    }
}

fn seg4_to_array(c: Seg4) -> [f32; 4] {
    [c.x0, c.y0, c.x1, c.y1]
}

fn make_simple_pipeline(
    device: &ProtocolObject<dyn MTLDevice>,
    library: &ProtocolObject<dyn MTLLibrary>,
    name: &str,
) -> Result<Retained<ProtocolObject<dyn MTLComputePipelineState>>, MetalError> {
    let fn_name = NSString::from_str(name);
    let func = library
        .newFunctionWithName(&fn_name)
        .ok_or_else(|| MetalError::MissingFunction { name: name.to_owned() })?;
    device
        .newComputePipelineStateWithFunction_error(&func)
        .map_err(|e| MetalError::build_pipeline(name, e))
}

fn get_or_build_fine(
    device: &ProtocolObject<dyn MTLDevice>,
    library: &ProtocolObject<dyn MTLLibrary>,
    cache: &mut [Option<Retained<ProtocolObject<dyn MTLComputePipelineState>>>; 16],
    features: usize,
) -> Result<Retained<ProtocolObject<dyn MTLComputePipelineState>>, MetalError> {
    if let Some(pso) = &cache[features] {
        return Ok(pso.clone());
    }
    let constants = MTLFunctionConstantValues::new();
    for bit in 0..4usize {
        let enabled: bool = (features & (1 << bit)) != 0;
        let ptr = NonNull::new((&raw const enabled).cast::<c_void>().cast_mut()).expect("non-null stack bool");
        // SAFETY: `enabled` is a valid `bool` for `MTLDataType::Bool`.
        unsafe {
            constants.setConstantValue_type_atIndex(ptr, MTLDataType::Bool, bit);
        }
    }
    let fn_name = NSString::from_str("fine");
    let func = library
        .newFunctionWithName_constantValues_error(&fn_name, &constants)
        .map_err(|e| MetalError::specialize_fine(features, e))?;
    let pso = device
        .newComputePipelineStateWithFunction_error(&func)
        .map_err(|e| MetalError::build_fine_pipeline(features, e))?;
    cache[features] = Some(pso.clone());
    Ok(pso)
}

fn make_sampler(
    device: &ProtocolObject<dyn MTLDevice>,
    filter: MTLSamplerMinMagFilter,
    mip: MTLSamplerMipFilter,
) -> Result<Retained<ProtocolObject<dyn MTLSamplerState>>, MetalError> {
    let desc = MTLSamplerDescriptor::new();
    desc.setMinFilter(filter);
    desc.setMagFilter(filter);
    desc.setMipFilter(mip);
    desc.setSAddressMode(MTLSamplerAddressMode::ClampToEdge);
    desc.setTAddressMode(MTLSamplerAddressMode::ClampToEdge);
    device.newSamplerStateWithDescriptor(&desc).ok_or(MetalError::SamplerStateUnavailable)
}

fn make_blank_texture(device: &ProtocolObject<dyn MTLDevice>, format: MTLPixelFormat) -> Result<Retained<ProtocolObject<dyn MTLTexture>>, MetalError> {
    let desc = unsafe { MTLTextureDescriptor::texture2DDescriptorWithPixelFormat_width_height_mipmapped(format, 1, 1, false) };
    desc.setStorageMode(objc2_metal::MTLStorageMode::Shared);
    desc.setUsage(MTLTextureUsage::ShaderRead);
    device.newTextureWithDescriptor(&desc).ok_or(MetalError::BlankTextureUnavailable)
}

fn ensure_target_texture(
    device: &ProtocolObject<dyn MTLDevice>,
    slot: &mut Option<Retained<ProtocolObject<dyn MTLTexture>>>,
    size: &mut (u32, u32),
    width: u32,
    height: u32,
) -> Result<Retained<ProtocolObject<dyn MTLTexture>>, MetalError> {
    // Bucket Metal texture dimensions to 256px steps so live window resize reuses the
    // backing texture instead of reallocating an `MTLTexture` on every drag pixel.
    let bucket = |n: u32| n.div_ceil(256).saturating_mul(256).min(MAX_TEXTURE_DIM);
    let bw = bucket(width);
    let bh = bucket(height);
    if let Some(tex) = slot
        && size.0 >= width
        && size.1 >= height
        && size.0 <= bw.saturating_add(256)
        && size.1 <= bh.saturating_add(256)
    {
        return Ok(tex.clone());
    }
    let desc =
        unsafe { MTLTextureDescriptor::texture2DDescriptorWithPixelFormat_width_height_mipmapped(MTLPixelFormat::RGBA8Unorm, bw as usize, bh as usize, false) };
    desc.setStorageMode(objc2_metal::MTLStorageMode::Shared);
    desc.setUsage(MTLTextureUsage::ShaderRead | MTLTextureUsage::ShaderWrite);
    let tex = device
        .newTextureWithDescriptor(&desc)
        .ok_or(MetalError::TargetTextureAlloc { width: bw, height: bh })?;
    *slot = Some(tex.clone());
    *size = (bw, bh);
    Ok(tex)
}

fn ensure_shared_buffer(
    device: &ProtocolObject<dyn MTLDevice>,
    slot: &mut Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    needed_bytes: usize,
) -> Result<Retained<ProtocolObject<dyn MTLBuffer>>, MetalError> {
    let needed = needed_bytes.max(64);
    if let Some(buf) = slot
        && buf.length() >= needed
    {
        return Ok(buf.clone());
    }
    let alloc_len = needed.checked_next_power_of_two().ok_or(MetalError::BufferSizeOverflow { needed })?.max(256);
    let buf = device
        .newBufferWithLength_options(alloc_len, MTLResourceOptions::StorageModeShared)
        .ok_or(MetalError::BufferAlloc { bytes: alloc_len })?;
    *slot = Some(buf.clone());
    Ok(buf)
}

fn upload_slice<T: Copy>(
    device: &ProtocolObject<dyn MTLDevice>,
    slot: &mut Option<Retained<ProtocolObject<dyn MTLBuffer>>>,
    empty: &Retained<ProtocolObject<dyn MTLBuffer>>,
    data: &[T],
) -> Result<Retained<ProtocolObject<dyn MTLBuffer>>, MetalError> {
    if data.is_empty() {
        return Ok(empty.clone());
    }
    let bytes = std::mem::size_of_val(data);
    let buf = ensure_shared_buffer(device, slot, bytes)?;
    // SAFETY: `buf` is StorageModeShared with length >= `bytes`, and `T: Copy`.
    unsafe {
        std::ptr::copy_nonoverlapping(data.as_ptr().cast::<u8>(), buf.contents().as_ptr().cast::<u8>(), bytes);
    }
    Ok(buf)
}

fn encode_fill_tex(
    enc: &ProtocolObject<dyn MTLComputeCommandEncoder>,
    pso: &ProtocolObject<dyn MTLComputePipelineState>,
    target: &ProtocolObject<dyn MTLTexture>,
    width: u32,
    height: u32,
    color: [f32; 4],
) {
    enc.setComputePipelineState(pso);
    unsafe {
        enc.setTexture_atIndex(Some(target), 0);
        let ptr = NonNull::new((&raw const color).cast::<c_void>().cast_mut()).expect("non-null stack color");
        enc.setBytes_length_atIndex(ptr, size_of::<[f32; 4]>(), 0);
    }
    let grid = MTLSize {
        width: (width as usize).div_ceil(16),
        height: (height as usize).div_ceil(16),
        depth: 1,
    };
    let tg = MTLSize {
        width: 16,
        height: 16,
        depth: 1,
    };
    enc.dispatchThreadgroups_threadsPerThreadgroup(grid, tg);
}

fn encode_clear_tex(
    enc: &ProtocolObject<dyn MTLComputeCommandEncoder>,
    pso: &ProtocolObject<dyn MTLComputePipelineState>,
    target: &ProtocolObject<dyn MTLTexture>,
    width: u32,
    height: u32,
) {
    enc.setComputePipelineState(pso);
    unsafe {
        enc.setTexture_atIndex(Some(target), 0);
    }
    let grid = MTLSize {
        width: (width as usize).div_ceil(16),
        height: (height as usize).div_ceil(16),
        depth: 1,
    };
    let tg = MTLSize {
        width: 16,
        height: 16,
        depth: 1,
    };
    enc.dispatchThreadgroups_threadsPerThreadgroup(grid, tg);
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::raster::binner::Binner;
    use crate::raster::encode::record_solid;
    use crate::raster::strip_scene::StripScene;

    #[test]
    fn metal_rasterizer_renders_solid_rect_with_exact_bgra_pixels() {
        let Ok(mut raster) = MetalRasterizer::new() else {
            return;
        };
        let mut scene = StripScene::new();
        let mut binner = Binner::new(8, 256);
        scene.set_clear_color(Seg4::new(240.0 / 255.0, 244.0 / 255.0, 248.0 / 255.0, 1.0));
        let draw = record_solid(&mut scene, 0, 1.0, 1.0, 0.0, 0.0, 1.0, 1.0, 0);
        binner.bin_rect(&mut scene, draw, 16.0, 16.0, 48.0, 48.0, 64, 64);

        let mut out = Vec::new();
        raster.rasterize_bgra(&scene, 64, 64, &mut out).expect("Metal rasterize succeeds");
        assert_eq!(out.len(), 64 * 64 * 4);

        let bg = &out[(4 * 64 + 4) * 4..][..4];
        assert_eq!(bg, &[248, 244, 240, 255]);

        let fg = &out[(32 * 64 + 32) * 4..][..4];
        assert_eq!(fg, &[0, 0, 255, 255]);
    }

    #[test]
    fn metal_rasterizer_honors_even_odd_solid_donut_and_rejects_oversized_target() {
        let Ok(mut raster) = MetalRasterizer::new() else {
            return;
        };
        let mut scene = StripScene::new();
        let mut binner = Binner::new(8, 256);
        scene.set_clear_color(Seg4::new(1.0, 1.0, 1.0, 1.0));
        let draw = record_solid(&mut scene, 0, 1.0, 1.0, 0.0, 0.0, 1.0, 1.0, 1);
        let pts = [
            crate::raster::P2::new(8.0, 8.0),
            crate::raster::P2::new(56.0, 8.0),
            crate::raster::P2::new(56.0, 56.0),
            crate::raster::P2::new(8.0, 56.0),
            crate::raster::P2::new(20.0, 20.0),
            crate::raster::P2::new(44.0, 20.0),
            crate::raster::P2::new(44.0, 44.0),
            crate::raster::P2::new(20.0, 44.0),
        ];
        binner.closed_polylines(&pts, &[0, 4]);
        binner.bin(&mut scene, draw, 64, 64, true);

        let mut bgra = Vec::new();
        raster.rasterize_bgra(&scene, 64, 64, &mut bgra).expect("metal rasterize even-odd");
        let ring = (12 * 64 + 32) * 4;
        assert_eq!(&bgra[ring..ring + 4], &[0, 0, 255, 255]);
        let hole = (32 * 64 + 32) * 4;
        assert_eq!(&bgra[hole..hole + 4], &[255, 255, 255, 255]);

        assert!(raster.rasterize_bgra(&scene, MAX_TEXTURE_DIM + 1, 64, &mut bgra).is_err());
    }
}
