package dev.mygo

import android.content.ContentValues
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.MediaMuxer
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import org.json.JSONObject
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.OutputStream

/**
 * Android helper plugin providing:
 *  - saveToDownloads: direct MediaStore.Downloads write (Download/voiceweak/) on Android 10+
 *  - supportedEncoders: list of native MediaCodec audio formats (aac, and opus/ogg on API 29+)
 *  - encodeAudio: mono s16le PCM -> ADTS AAC (API 26+) or OggOpus (API 29+) via MediaCodec
 */
class DownloadsPlugin : MyGoPlugin {
    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        when (method) {
            "saveToDownloads" -> saveToDownloads(args, reply)
            "supportedEncoders" -> {
                val fmts = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    listOf("aac", "opus", "ogg")
                } else {
                    listOf("aac")
                }
                reply.success(mapOf("formats" to fmts))
            }
            "encodeAudio" -> encodeAudio(args, reply)
            else -> reply.failure(PluginFailure("UnknownMethod", "unknown method $method"))
        }
    }

    private fun saveToDownloads(args: JSONObject, reply: PluginReply) {
        val srcPath = args.optString("src", "")
        val fileName = args.optString("name", "").replace('/', '_').ifEmpty { "voiceweak.wav" }
        val ext = fileName.substringAfterLast('.', "").lowercase()
        val fallbackMime = args.optString("mime", "application/octet-stream").ifEmpty { "application/octet-stream" }
        val mime = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: fallbackMime
        val subdir = args.optString("subdir", "").trim('/').replace("..", "")
        if (srcPath.isEmpty()) {
            reply.failure(PluginFailure("InvalidArgs", "missing src path"))
            return
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            reply.failure(PluginFailure("LegacyAPI", "MediaStore.Downloads requires Android 10+"))
            return
        }
        Thread {
            val resolver = PluginHost.context.contentResolver
            val relPath = if (subdir.isNotEmpty()) {
                Environment.DIRECTORY_DOWNLOADS + "/" + subdir
            } else {
                Environment.DIRECTORY_DOWNLOADS
            }
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, fileName)
                put(MediaStore.Downloads.MIME_TYPE, mime)
                put(MediaStore.Downloads.RELATIVE_PATH, relPath)
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            if (uri == null) {
                reply.failure(PluginFailure("InsertFailed", "could not create entry in $relPath"))
                return@Thread
            }
            try {
                val out = resolver.openOutputStream(uri)
                    ?: throw IllegalStateException("openOutputStream returned null")
                out.use { dst ->
                    File(srcPath).inputStream().use { src -> src.copyTo(dst) }
                }
                val done = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
                resolver.update(uri, done, null, null)
                var actualName = fileName
                resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                    if (c.moveToFirst()) actualName = c.getString(0) ?: actualName
                }
                reply.success(mapOf("display" to "$relPath/$actualName", "uri" to uri.toString()))
            } catch (e: Exception) {
                runCatching { resolver.delete(uri, null, null) }
                reply.failure(PluginFailure("WriteFailed", e.message ?: e.toString()))
            }
        }.start()
    }

    private fun encodeAudio(args: JSONObject, reply: PluginReply) {
        val srcPath = args.optString("src", "")
        val dstPath = args.optString("dst", "")
        val format = args.optString("format", "").lowercase()
        val sampleRate = args.optInt("sampleRate", 48000)
        if (srcPath.isEmpty() || dstPath.isEmpty() || sampleRate <= 0) {
            reply.failure(PluginFailure("InvalidArgs", "missing src/dst/sampleRate"))
            return
        }
        Thread {
            try {
                when (format) {
                    "aac" -> encodeAACAdts(File(srcPath), File(dstPath), sampleRate)
                    "opus", "ogg" -> {
                        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
                            throw UnsupportedOperationException("OggOpus MediaMuxer requires Android 10+")
                        }
                        encodeOggOpus(File(srcPath), File(dstPath), sampleRate)
                    }
                    else -> throw IllegalArgumentException("unsupported native format: $format")
                }
                reply.success(mapOf("ok" to true))
            } catch (e: Exception) {
                runCatching { File(dstPath).delete() }
                reply.failure(PluginFailure("EncodeFailed", e.message ?: e.toString()))
            }
        }.start()
    }

    private fun encodeAACAdts(src: File, dst: File, sampleRate: Int) {
        val mediaFmt = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_AAC, sampleRate, 1).apply {
            setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC)
            setInteger(MediaFormat.KEY_BIT_RATE, 128_000)
            setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 16_384)
        }
        val codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_AAC)
        try {
            codec.configure(mediaFmt, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            codec.start()
            BufferedOutputStream(FileOutputStream(dst), 32_768).use { out ->
                FileInputStream(src).use { input ->
                    val info = MediaCodec.BufferInfo()
                    val chunk = ByteArray(8192)
                    var outBuf = ByteArray(4096)
                    var totalSamples = 0L
                    var inputDone = false
                    var outputDone = false
                    while (!outputDone) {
                        if (!inputDone) {
                            val inIdx = codec.dequeueInputBuffer(10_000)
                            if (inIdx >= 0) {
                                val buf = codec.getInputBuffer(inIdx)!!
                                buf.clear()
                                val want = minOf(chunk.size, buf.remaining()) and 1.inv()
                                val n = input.read(chunk, 0, want)
                                if (n <= 0) {
                                    val ptsUs = totalSamples * 1_000_000L / sampleRate
                                    codec.queueInputBuffer(inIdx, 0, 0, ptsUs, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                                    inputDone = true
                                } else {
                                    buf.put(chunk, 0, n)
                                    val ptsUs = totalSamples * 1_000_000L / sampleRate
                                    totalSamples += n / 2
                                    codec.queueInputBuffer(inIdx, 0, n, ptsUs, 0)
                                }
                            }
                        }
                        while (true) {
                            val outIdx = codec.dequeueOutputBuffer(info, if (inputDone) 10_000 else 0)
                            if (outIdx == MediaCodec.INFO_TRY_AGAIN_LATER) break
                            if (outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) continue
                            if (outIdx >= 0) {
                                val isConfig = (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0
                                if (!isConfig && info.size > 0) {
                                    val buf = codec.getOutputBuffer(outIdx)!!
                                    buf.position(info.offset)
                                    buf.limit(info.offset + info.size)
                                    if (outBuf.size < info.size) outBuf = ByteArray(info.size)
                                    buf.get(outBuf, 0, info.size)
                                    writeADTSHeader(out, info.size + 7, sampleRate, 1)
                                    out.write(outBuf, 0, info.size)
                                }
                                codec.releaseOutputBuffer(outIdx, false)
                                if ((info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) {
                                    outputDone = true
                                    break
                                }
                            }
                        }
                    }
                }
            }
        } finally {
            runCatching { codec.stop() }
            runCatching { codec.release() }
        }
    }

    private fun encodeOggOpus(src: File, dst: File, sampleRate: Int) {
        val mediaFmt = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, sampleRate, 1).apply {
            setInteger(MediaFormat.KEY_BIT_RATE, 96_000)
            setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 16_384)
        }
        val codec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
        val muxer = MediaMuxer(dst.absolutePath, MediaMuxer.OutputFormat.MUXER_OUTPUT_OGG)
        var muxerStarted = false
        var trackIndex = -1
        try {
            codec.configure(mediaFmt, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            codec.start()
            FileInputStream(src).use { input ->
                val info = MediaCodec.BufferInfo()
                val chunk = ByteArray(8192)
                var totalSamples = 0L
                var inputDone = false
                var outputDone = false
                while (!outputDone) {
                    if (!inputDone) {
                        val inIdx = codec.dequeueInputBuffer(10_000)
                        if (inIdx >= 0) {
                            val buf = codec.getInputBuffer(inIdx)!!
                            buf.clear()
                            val want = minOf(chunk.size, buf.remaining()) and 1.inv()
                            val n = input.read(chunk, 0, want)
                            if (n <= 0) {
                                val ptsUs = totalSamples * 1_000_000L / sampleRate
                                codec.queueInputBuffer(inIdx, 0, 0, ptsUs, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                                inputDone = true
                            } else {
                                buf.put(chunk, 0, n)
                                val ptsUs = totalSamples * 1_000_000L / sampleRate
                                totalSamples += n / 2
                                codec.queueInputBuffer(inIdx, 0, n, ptsUs, 0)
                            }
                        }
                    }
                    while (true) {
                        val outIdx = codec.dequeueOutputBuffer(info, if (inputDone) 10_000 else 0)
                        if (outIdx == MediaCodec.INFO_TRY_AGAIN_LATER) break
                        if (outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                            if (!muxerStarted) {
                                trackIndex = muxer.addTrack(codec.outputFormat)
                                muxer.start()
                                muxerStarted = true
                            }
                            continue
                        }
                        if (outIdx >= 0) {
                            val isConfig = (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0
                            if (!isConfig && info.size > 0 && muxerStarted) {
                                val buf = codec.getOutputBuffer(outIdx)!!
                                buf.position(info.offset)
                                buf.limit(info.offset + info.size)
                                muxer.writeSampleData(trackIndex, buf, info)
                            }
                            codec.releaseOutputBuffer(outIdx, false)
                            if ((info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) {
                                outputDone = true
                                break
                            }
                        }
                    }
                }
            }
        } finally {
            runCatching { codec.stop() }
            runCatching { codec.release() }
            if (muxerStarted) {
                runCatching { muxer.stop() }
            }
            runCatching { muxer.release() }
        }
    }

    private fun writeADTSHeader(out: OutputStream, packetLen: Int, sampleRate: Int, channels: Int) {
        val freqIdx = when (sampleRate) {
            96000 -> 0; 88200 -> 1; 64000 -> 2; 48000 -> 3
            44100 -> 4; 32000 -> 5; 24000 -> 6; 22050 -> 7
            16000 -> 8; 12000 -> 9; 11025 -> 10; 8000 -> 11
            7350 -> 12; else -> 3
        }
        val profile = 2 // AAC-LC
        val h = ByteArray(7)
        h[0] = 0xFF.toByte()
        h[1] = 0xF1.toByte() // MPEG-4, layer 0, no CRC
        h[2] = (((profile - 1) shl 6) or (freqIdx shl 2) or (channels ushr 2)).toByte()
        h[3] = (((channels and 3) shl 6) or ((packetLen ushr 11) and 3)).toByte()
        h[4] = ((packetLen ushr 3) and 0xFF).toByte()
        h[5] = (((packetLen and 7) shl 5) or 0x1F).toByte()
        h[6] = 0xFC.toByte()
        out.write(h)
    }
}
