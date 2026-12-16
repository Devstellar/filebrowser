package transcoding

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func TestVideoRevisionScopesSessionReuse(t *testing.T) {
	mgr, _ := newTestManager(t, nil)
	in := testInput(t, "u", "/movie.mkv")
	in.UserLimit = 3
	if err := os.WriteFile(in.RealPath, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	original := mustStart(t, mgr, in)
	key, err := mediacache.Stat(in.RealPath)
	if err != nil {
		t.Fatal(err)
	}
	in.CopyVideoRevision = videoRevision(key)
	in.ClientID = "other"
	copySession := mustStart(t, mgr, in)
	if original.ID == copySession.ID || mustStart(t, mgr, in).ID != copySession.ID {
		t.Fatal("session reuse must respect video support")
	}
	in.Profile = ProfileBalanced
	if in.validVideoRevision() != "" {
		t.Fatal("balanced must encode")
	}
	in.Profile = ProfileQuality
	if err := os.WriteFile(in.RealPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if in.validVideoRevision() != "" {
		t.Fatal("stale revision accepted")
	}
}

func TestRemuxAudioScopesSessionReuse(t *testing.T) {
	limit := settings.Config.Integrations.Media.Transcode.MaxConcurrent
	settings.Config.Integrations.Media.Transcode.MaxConcurrent = 4
	t.Cleanup(func() { settings.Config.Integrations.Media.Transcode.MaxConcurrent = limit })
	mgr, _ := newTestManager(t, nil)
	in := testInput(t, "u", "/audio.mkv")
	in.UserLimit = 4
	if err := os.WriteFile(in.RealPath, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	key, err := mediacache.Stat(in.RealPath)
	if err != nil {
		t.Fatal(err)
	}
	original := mustStart(t, mgr, in)
	in.RemuxAudioCodec = "opus"
	in.CopyVideoRevision = "stale"
	if mustStart(t, mgr, in).ID != original.ID {
		t.Fatal("stale revision must discard audio support")
	}
	in.CopyVideoRevision = videoRevision(key)
	in.RemuxAudioCodec = ""
	in.ClientID = "aac"
	aac := mustStart(t, mgr, in)
	in.RemuxAudioCodec = "eac3"
	if mustStart(t, mgr, in).ID != aac.ID {
		t.Fatal("unsupported audio must reuse the AAC session")
	}
	seen := map[string]bool{original.ID: true, aac.ID: true}
	for _, codec := range []string{"opus", "flac"} {
		in.RemuxAudioCodec = codec
		in.ClientID = codec
		session := mustStart(t, mgr, in)
		if seen[session.ID] || mustStart(t, mgr, in).ID != session.ID {
			t.Fatalf("wrong session reuse for %s", codec)
		}
		seen[session.ID] = true
	}
}

func TestRemuxAudioPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("encodes fixtures")
	}
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	withTranscodeProfiles(t)
	previous := settings.Config.Server.CacheDir
	settings.Config.Server.CacheDir = dir
	t.Cleanup(func() { settings.Config.Server.CacheDir = previous })
	if err := ffmpeg.Initialize(ctx, ffmpeg.InitOptions{FFmpegPath: ff, CacheDir: dir, SkipHWTests: true}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ audio, other string }{
		{"opus", "flac"}, {"flac", "opus"},
	} {
		t.Run(tc.audio, func(t *testing.T) {
			path := filepath.Join(dir, tc.audio+".mkv")
			out, err := exec.CommandContext(ctx, ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=128x96:rate=12",
				"-f", "lavfi", "-i", "sine=sample_rate=48000", "-t", "8", "-g", "24", "-c:v", "libx264", "-ac", "2", "-c:a", tc.audio, "-strict:a", "experimental", path).CombinedOutput()
			if err != nil {
				t.Fatalf("fixture: %v: %s", err, out)
			}
			config, err := ProbeVideoConfiguration(ctx, path)
			if err != nil || config.Codec == "" || config.Revision == "" {
				t.Fatalf("video configuration: %+v, %v", config, err)
			}
			engine := NewMediaEngine()
			remux, err := engine.BuildPlan(ctx, path, ProfileQuality, copySupport{revision: config.Revision, audio: tc.audio})
			if tc.audio == "flac" && !ffmpeg.Get().Capabilities().FeatureFlags.FLACInMP4 {
				if err != nil || remux.remux || !remux.videoCopy {
					t.Fatalf("expected AAC on older FFmpeg: %v", err)
				}
				return
			}
			if err != nil || !remux.remux || remux.videoCopy || remux.needsTranscode {
				t.Fatalf("expected remux for %s: %v", tc.audio, err)
			}
			for _, support := range []copySupport{{}, {revision: "stale", audio: tc.audio}, {revision: config.Revision, audio: tc.other}} {
				fallback, err := engine.BuildPlan(ctx, path, ProfileQuality, support)
				if err != nil || fallback.remux || !fallback.videoCopy || fallback.cacheFingerprint == remux.cacheFingerprint {
					t.Fatalf("expected separate AAC plan for %+v: %v", support, err)
				}
			}
		})
	}
}
