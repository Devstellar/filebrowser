import { afterEach, describe, expect, it, vi } from 'vitest';
import { probeHlsVideo } from '@/api/transcode.js';
import { canNegotiateVideo, supportedHlsCopy } from './hlsVideoSupport.js';

vi.mock('hls.js', () => ({ default: { isSupported: () => true } }));
vi.mock('@/api/transcode.js', () => ({ probeHlsVideo: vi.fn() }));

describe('HLS video negotiation', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
  });

  it('avoids probing native playback, constrained profiles and default codecs', () => {
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    for (const mode of ['native', 'balanced', 'datasaver']) {
      expect(canNegotiateVideo(mode, 'hevc')).toBe(false);
      expect(canNegotiateVideo(mode, 'h264', 'opus')).toBe(false);
    }
    expect(canNegotiateVideo('quality', 'h264')).toBe(false);
    expect(canNegotiateVideo('quality', undefined)).toBe(false);
    expect(canNegotiateVideo('quality', 'HEVC')).toBe(true);
    vi.stubGlobal('MediaSource', undefined);
    expect(canNegotiateVideo('quality', 'hevc')).toBe(false);
  });

  it('requires the specific decoder configuration and compatible output pair', async () => {
    const isTypeSupported = vi.fn().mockReturnValue(true);
    vi.stubGlobal('MediaSource', { isTypeSupported });
    probeHlsVideo.mockResolvedValue({ codec: 'av01.0.13M.10', revision: 'v1' });
    expect(await supportedHlsCopy({})).toEqual({ copyVideoRevision: 'v1' });
    expect(isTypeSupported).toHaveBeenCalledWith('video/mp4; codecs="av01.0.13M.10,mp4a.40.2"');
    isTypeSupported.mockReturnValueOnce(true).mockReturnValueOnce(false);
    expect(await supportedHlsCopy({})).toBeUndefined();
    probeHlsVideo.mockRejectedValueOnce(new Error('timeout'));
    expect(await supportedHlsCopy({})).toBeUndefined();
  });

  it.each(['opus', 'flac'])('checks the %s track and actual pair before remux', async audio => {
    const isTypeSupported = vi.fn().mockReturnValue(true);
    vi.stubGlobal('MediaSource', { isTypeSupported });
    expect(canNegotiateVideo('quality', 'h264', audio)).toBe(true);
    for (const codec of ['avc1.640028', 'hvc1.1.6.L60.90']) {
      probeHlsVideo.mockResolvedValue({ codec, revision: 'r' });
      isTypeSupported.mockReturnValue(true);
      expect(await supportedHlsCopy({}, audio.toUpperCase())).toEqual({
        copyVideoRevision: 'r', remuxAudioCodec: audio,
      });
      for (const unsupported of [`audio/mp4; codecs="${audio}"`, `video/mp4; codecs="${codec},${audio}"`]) {
        isTypeSupported.mockImplementation(type => type !== unsupported);
        expect(await supportedHlsCopy({}, audio)).toEqual(codec.startsWith('avc1.') ? undefined : { copyVideoRevision: 'r' });
      }
    }
  });

  it('keeps untested combinations on AAC even with positive MSE answers', async () => {
    vi.stubGlobal('MediaSource', { isTypeSupported: () => true });
    probeHlsVideo.mockResolvedValue({ codec: 'hvc1.1.6.L60.90', revision: 'r' });
    for (const audio of ['aac', 'ac3', 'eac3', 'mp3', 'dts', undefined]) {
      expect(canNegotiateVideo('quality', 'h264', audio)).toBe(false);
      expect(await supportedHlsCopy({}, audio)).toEqual({ copyVideoRevision: 'r' });
    }
    probeHlsVideo.mockResolvedValue({ codec: 'av01.0.13M.10', revision: 'r' });
    expect(await supportedHlsCopy({}, 'opus')).toEqual({ copyVideoRevision: 'r' });
  });
});
