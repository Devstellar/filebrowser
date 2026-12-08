package transcoding

import (
	"strings"
	"testing"
)

func TestSubtitleWindowPreservesCueAcrossBoundary(t *testing.T) {
	input := "WEBVTT\n\n00:00:10.000 --> 00:00:14.000 align:start\nfirst\n\n00:00:12.000 --> 00:00:13.000\nsecond\n"
	content, watermark := subtitleWindow(input, 0, 0)
	if watermark != 12 || !strings.Contains(content, "00:00:10.000 --> 00:00:14.000 align:start\nfirst") || strings.Contains(content, "second") {
		t.Fatalf("unexpected first window and watermark %v: %s", watermark, content)
	}
	content, _ = subtitleWindow(input, 0, 12)
	if strings.Contains(content, "first") || !strings.Contains(content, "00:00:12.000 --> 00:00:13.000\nsecond") {
		t.Fatalf("unexpected next window: %s", content)
	}
}

func TestSubtitleWindowRestoresSeekOffset(t *testing.T) {
	input := "WEBVTT\n\n00:03.125 --> 00:05.250\ncaption\n"
	content, _ := subtitleWindow(input, 24, 24)
	if !strings.Contains(content, "00:00:27.125 --> 00:00:29.250\ncaption") {
		t.Fatalf("unexpected timestamp: %s", content)
	}
}
