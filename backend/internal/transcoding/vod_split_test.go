package transcoding

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestHLSOversizedCopySegment(t *testing.T) {
	if testing.Short() {
		t.Skip("encodes a fixture")
	}
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "variable-gop.mkv")
	out, err := exec.Command(ffmpegPath, "-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=128x96:rate=25:duration=20",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=20",
		"-c:v", "libx264", "-g", "300", "-keyint_min", "1", "-sc_threshold", "0",
		"-force_key_frames", "0,2,12.52,16", "-c:a", "ac3", path).CombinedOutput()
	if err != nil {
		t.Fatalf("fixture: %v: %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if initErr := ffmpeg.Initialize(ctx, ffmpeg.InitOptions{FFmpegPath: ffmpegPath, CacheDir: dir, SkipHWTests: true}); initErr != nil {
		t.Fatal(initErr)
	}
	withTranscodeProfiles(t)
	previousCacheDir := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = dir
	t.Cleanup(func() { settings.Config.Server.CacheDir = previousCacheDir })

	engine := NewMediaEngine()
	plan, err := engine.BuildPlan(ctx, path, ProfileQuality)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.videoCopy || plan.needsTranscode || !plan.copySegmentsSplit {
		t.Fatalf("expected split stream-copy plan: copy=%v transcode=%v split=%v", plan.videoCopy, plan.needsTranscode, plan.copySegmentsSplit)
	}
	original := ffmpeg.BuildVODSegmentList(plan.mediaDurationSec, plan.segmentSec, 0, plan.keyframes)
	if vodMaxSegmentDuration(original) <= maxCopySegmentDurationSec(plan.segmentSec) {
		t.Fatalf("fixture does not exercise oversized segmentation: %+v", original)
	}
	if plan.vodList.Count() != original.Count()+1 || vodMaxSegmentDuration(plan.vodList) > maxCopySegmentDurationSec(plan.segmentSec) {
		t.Fatalf("unexpected split plan: %+v", plan.vodList)
	}
	if !strings.HasSuffix(plan.cacheFingerprint, "-split-v1-bounded-v4-absolute") {
		t.Fatalf("split cache not isolated: %s", plan.cacheFingerprint)
	}
	outDir := t.TempDir()
	job, err := engine.StartVODJob(ctx, path, outDir, plan, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer job.Cancel()
	if err := job.Wait(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < plan.vodList.Count(); i++ {
		ok, err := ffmpeg.HLSVODExplicitCopySegmentReady(outDir, i, false)
		if err != nil || !ok {
			t.Fatalf("segment %d not publishable: ready=%v err=%v", i, ok, err)
		}
	}
}
