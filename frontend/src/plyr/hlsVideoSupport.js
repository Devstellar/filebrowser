import Hls from 'hls.js';
import { probeHlsVideo } from '@/api/transcode.js';

function remuxCandidate(audioCodec) {
  const codec = audioCodec?.toLowerCase();
  return codec === 'opus' || codec === 'flac' ? codec : undefined;
}

// Only negotiate on the MSE path where the player can recover a rejected copy.
// H.264 already defaults to video copy, so only probe it for a possible remux.
export function canNegotiateVideo(mode, codec, audioCodec) {
  const video = codec?.toLowerCase();
  const candidate = ['hevc', 'h265', 'av1', 'vp9'].includes(video)
    || (video === 'h264' && Boolean(remuxCandidate(audioCodec)));
  return mode === 'quality' && candidate
    && Boolean(globalThis.MediaSource?.isTypeSupported) && Hls.isSupported();
}

export async function supportedHlsCopy(request, audioCodec) {
  try {
    const { codec, revision } = await probeHlsVideo(request);
    if (!codec || !revision) return undefined;
    // The server can still select AAC if the first track differs from metadata.
    const accepts = codecs => MediaSource.isTypeSupported(`video/mp4; codecs="${codecs}"`);
    if (!accepts(codec) || !accepts(`${codec},mp4a.40.2`)) return undefined;
    const audio = remuxCandidate(audioCodec);
    if (audio && /^(avc1|hvc1)\./.test(codec)
      && MediaSource.isTypeSupported(`audio/mp4; codecs="${audio}"`)
      && accepts(`${codec},${audio}`)) {
      return { copyVideoRevision: revision, remuxAudioCodec: audio };
    }
    if (!codec.startsWith('avc1.')) return { copyVideoRevision: revision };
  } catch {
    // Missing API, timeout or inconclusive support keeps the existing planner.
  }
  return undefined;
}
