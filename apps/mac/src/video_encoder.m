#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

@interface VvMp4Writer : NSObject
@property(nonatomic, strong) AVAssetWriter *writer;
@property(nonatomic, strong) AVAssetWriterInput *input;
@property(nonatomic, strong) AVAssetWriterInputPixelBufferAdaptor *adaptor;
@property(nonatomic, assign) uint32_t width;
@property(nonatomic, assign) uint32_t height;
@property(nonatomic, assign) int32_t fps;
@end

@implementation VvMp4Writer
@end

static void set_error(char *buffer, size_t capacity, NSString *message) {
    if (buffer && capacity > 0) {
        snprintf(buffer, capacity, "%s", message.UTF8String ?: "MP4 encoder failed");
    }
}

void *vv_mp4_writer_create(
    const char *out_path,
    uint32_t width,
    uint32_t height,
    int32_t fps,
    char *error,
    size_t capacity
) {
    @autoreleasepool {
        if (!out_path || out_path[0] == '\0') {
            set_error(error, capacity, @"output path is empty");
            return NULL;
        }
        if (width < 2 || height < 2 || (width % 2) != 0 || (height % 2) != 0) {
            set_error(error, capacity, @"MP4 width and height must be even integers >= 2");
            return NULL;
        }
        if (fps < 1 || fps > 240) {
            set_error(error, capacity, @"MP4 fps must be between 1 and 240");
            return NULL;
        }

        NSString *pathStr = [NSString stringWithUTF8String:out_path];
        if (!pathStr) {
            set_error(error, capacity, @"output path is not valid UTF-8");
            return NULL;
        }
        NSURL *url = [NSURL fileURLWithPath:pathStr];
        NSFileManager *fm = [NSFileManager defaultManager];
        if ([fm fileExistsAtPath:pathStr]) {
            NSError *rmErr = nil;
            if (![fm removeItemAtURL:url error:&rmErr]) {
                set_error(error, capacity, rmErr.localizedDescription ?: @"failed to replace existing file");
                return NULL;
            }
        }

        NSError *writerErr = nil;
        AVAssetWriter *writer = [AVAssetWriter assetWriterWithURL:url fileType:AVFileTypeMPEG4 error:&writerErr];
        if (!writer) {
            set_error(error, capacity, writerErr.localizedDescription ?: @"failed to create AVAssetWriter");
            return NULL;
        }
        writer.shouldOptimizeForNetworkUse = YES;

        uint64_t pixelCount = (uint64_t)width * (uint64_t)height;
        uint64_t bitrate = pixelCount * 6ULL;
        if (bitrate < 2500000ULL) {
            bitrate = 2500000ULL;
        } else if (bitrate > 24000000ULL) {
            bitrate = 24000000ULL;
        }

        NSDictionary *compression = @{
            AVVideoExpectedSourceFrameRateKey : @(fps),
            AVVideoMaxKeyFrameIntervalKey : @(fps * 2),
            AVVideoAverageBitRateKey : @(bitrate),
            AVVideoProfileLevelKey : AVVideoProfileLevelH264HighAutoLevel,
            AVVideoAllowFrameReorderingKey : @NO,
        };
        NSDictionary *colorProps = @{
            AVVideoColorPrimariesKey : AVVideoColorPrimaries_ITU_R_709_2,
            AVVideoTransferFunctionKey : AVVideoTransferFunction_ITU_R_709_2,
            AVVideoYCbCrMatrixKey : AVVideoYCbCrMatrix_ITU_R_709_2,
        };
        NSDictionary *outputSettings = @{
            AVVideoCodecKey : AVVideoCodecTypeH264,
            AVVideoWidthKey : @(width),
            AVVideoHeightKey : @(height),
            AVVideoColorPropertiesKey : colorProps,
            AVVideoCompressionPropertiesKey : compression,
        };

        AVAssetWriterInput *input = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeVideo
                                                                       outputSettings:outputSettings];
        input.expectsMediaDataInRealTime = NO;

        NSDictionary *bufferAttrs = @{
            (NSString *)kCVPixelBufferPixelFormatTypeKey : @(kCVPixelFormatType_32BGRA),
            (NSString *)kCVPixelBufferWidthKey : @(width),
            (NSString *)kCVPixelBufferHeightKey : @(height),
            (NSString *)kCVPixelBufferIOSurfacePropertiesKey : @{},
        };

        AVAssetWriterInputPixelBufferAdaptor *adaptor =
            [AVAssetWriterInputPixelBufferAdaptor assetWriterInputPixelBufferAdaptorWithAssetWriterInput:input
                                                                             sourcePixelBufferAttributes:bufferAttrs];
        if (![writer canAddInput:input]) {
            set_error(error, capacity, @"AVAssetWriter rejected H.264 video input");
            return NULL;
        }
        [writer addInput:input];

        if (![writer startWriting]) {
            set_error(error, capacity, writer.error.localizedDescription ?: @"AVAssetWriter failed to start");
            return NULL;
        }
        [writer startSessionAtSourceTime:kCMTimeZero];

        VvMp4Writer *holder = [VvMp4Writer new];
        holder.writer = writer;
        holder.input = input;
        holder.adaptor = adaptor;
        holder.width = width;
        holder.height = height;
        holder.fps = fps;
        return (__bridge_retained void *)holder;
    }
}

bool vv_mp4_writer_append_bgra(
    void *handle,
    const uint8_t *bgra,
    uint32_t width,
    uint32_t height,
    int64_t frame_index,
    int32_t fps,
    char *error,
    size_t capacity
) {
    @autoreleasepool {
        if (!handle || !bgra) {
            set_error(error, capacity, @"invalid MP4 writer handle or pixel buffer");
            return false;
        }
        VvMp4Writer *holder = (__bridge VvMp4Writer *)handle;
        if (width != holder.width || height != holder.height) {
            set_error(error, capacity, @"frame dimensions do not match MP4 writer");
            return false;
        }

        int waited = 0;
        while (!holder.input.isReadyForMoreMediaData) {
            if (holder.writer.status != AVAssetWriterStatusWriting) {
                set_error(error, capacity, holder.writer.error.localizedDescription ?: @"writer stopped while encoding");
                return false;
            }
            if (++waited > 120000) {
                set_error(error, capacity, @"timed out waiting for AVAssetWriter input");
                return false;
            }
            usleep(500);
        }

        CVPixelBufferRef pb = NULL;
        CVReturn status = kCVReturnError;
        if (holder.adaptor.pixelBufferPool != NULL) {
            status = CVPixelBufferPoolCreatePixelBuffer(kCFAllocatorDefault, holder.adaptor.pixelBufferPool, &pb);
        }
        if (status != kCVReturnSuccess || pb == NULL) {
            NSDictionary *attrs = @{
                (NSString *)kCVPixelBufferIOSurfacePropertiesKey : @{},
            };
            status = CVPixelBufferCreate(
                kCFAllocatorDefault,
                width,
                height,
                kCVPixelFormatType_32BGRA,
                (__bridge CFDictionaryRef)attrs,
                &pb
            );
        }
        if (status != kCVReturnSuccess || pb == NULL) {
            set_error(error, capacity, @"failed to allocate CVPixelBuffer for MP4 frame");
            return false;
        }

        CVBufferSetAttachment(
            pb,
            kCVImageBufferColorPrimariesKey,
            kCVImageBufferColorPrimaries_ITU_R_709_2,
            kCVAttachmentMode_ShouldPropagate
        );
        CVBufferSetAttachment(
            pb,
            kCVImageBufferTransferFunctionKey,
            kCVImageBufferTransferFunction_ITU_R_709_2,
            kCVAttachmentMode_ShouldPropagate
        );
        CVBufferSetAttachment(
            pb,
            kCVImageBufferYCbCrMatrixKey,
            kCVImageBufferYCbCrMatrix_ITU_R_709_2,
            kCVAttachmentMode_ShouldPropagate
        );

        CVPixelBufferLockBaseAddress(pb, 0);
        uint8_t *dst = (uint8_t *)CVPixelBufferGetBaseAddress(pb);
        size_t dstStride = CVPixelBufferGetBytesPerRow(pb);
        size_t srcStride = (size_t)width * 4;
        if (!dst || dstStride < srcStride) {
            CVPixelBufferUnlockBaseAddress(pb, 0);
            CVPixelBufferRelease(pb);
            set_error(error, capacity, @"invalid CVPixelBuffer base address or stride");
            return false;
        }
        for (uint32_t y = 0; y < height; y++) {
            memcpy(dst + (size_t)y * dstStride, bgra + (size_t)y * srcStride, srcStride);
        }
        CVPixelBufferUnlockBaseAddress(pb, 0);

        CMTime pts = CMTimeMake(frame_index, fps > 0 ? fps : holder.fps);
        BOOL appended = [holder.adaptor appendPixelBuffer:pb withPresentationTime:pts];
        CVPixelBufferRelease(pb);
        if (!appended) {
            set_error(error, capacity, holder.writer.error.localizedDescription ?: @"failed to append MP4 video frame");
            return false;
        }
        return true;
    }
}

bool vv_mp4_writer_finish(void *handle, char *error, size_t capacity) {
    @autoreleasepool {
        if (!handle) {
            set_error(error, capacity, @"invalid MP4 writer handle");
            return false;
        }
        VvMp4Writer *holder = (__bridge_transfer VvMp4Writer *)handle;
        if (holder.writer.status != AVAssetWriterStatusWriting) {
            set_error(error, capacity, holder.writer.error.localizedDescription ?: @"AVAssetWriter is not writing");
            return false;
        }
        [holder.input markAsFinished];
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        [holder.writer finishWritingWithCompletionHandler:^{
            dispatch_semaphore_signal(sem);
        }];
        dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER);
        if (holder.writer.status != AVAssetWriterStatusCompleted) {
            set_error(error, capacity, holder.writer.error.localizedDescription ?: @"AVAssetWriter did not complete");
            return false;
        }
        return true;
    }
}

void vv_mp4_writer_abort(void *handle) {
    @autoreleasepool {
        if (!handle) {
            return;
        }
        VvMp4Writer *holder = (__bridge_transfer VvMp4Writer *)handle;
        [holder.writer cancelWriting];
    }
}
