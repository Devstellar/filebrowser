package transcoding

import (
	"slices"
	"strings"
	"testing"
)

func TestSubtitlePiecesOverlapAcrossPlaybackWindows(t *testing.T) {
	key := t.Name()
	first, _ := parseSubtitlePiece("WEBVTT\n\n00:00:10.000 --> 00:00:14.000 align:start\nfirst\n", 0)
	second, _ := parseSubtitlePiece("WEBVTT\n\n00:01.000 --> 00:05.000 align:start\nfirst\n\n00:03.000 --> 00:04.000\nsecond\n", 9)
	rememberSubtitlePiece(key, subtitleInterval{0, 10.5}, first)
	rememberSubtitlePiece(key, subtitleInterval{9, 24}, second)

	gaps, cues := cachedSubtitleInterval(key, subtitleInterval{0, 12})
	content := renderSubtitleCues(cues)
	if len(gaps) != 0 || strings.Count(content, "00:00:10.000 --> 00:00:14.000 align:start\nfirst") != 1 || strings.Contains(content, "second") {
		t.Fatalf("unexpected first window, gaps %v: %s", gaps, content)
	}
	gaps, cues = cachedSubtitleInterval(key, subtitleInterval{12, 24})
	content = renderSubtitleCues(cues)
	if len(gaps) != 0 || !strings.Contains(content, "00:00:10.000 --> 00:00:14.000 align:start\nfirst") || !strings.Contains(content, "00:00:12.000 --> 00:00:13.000\nsecond") {
		t.Fatalf("unexpected second window, gaps %v: %s", gaps, content)
	}
}

func TestSubtitlePiecesReadOnlyUncoveredIntervals(t *testing.T) {
	key := t.Name()
	rememberSubtitlePiece(key, subtitleInterval{0, 10.5}, nil)
	rememberSubtitlePiece(key, subtitleInterval{11.5, 24}, nil)
	wanted := subtitleInterval{0, 12}
	gaps, _ := cachedSubtitleInterval(key, wanted)
	if !slices.Equal(gaps, []subtitleInterval{{10.5, 11.5}}) {
		t.Fatalf("unexpected gaps: %v", gaps)
	}
	rememberSubtitlePiece(key, subtitleInterval{10.25, 11.75}, nil)
	gaps, cues := cachedSubtitleInterval(key, wanted)
	if len(gaps) != 0 || len(cues) != 0 {
		t.Fatalf("empty interval must be cached, got gaps %v and cues %v", gaps, cues)
	}
}

func TestSubtitlePieceRestoresSeekOffset(t *testing.T) {
	cues, _ := parseSubtitlePiece("WEBVTT\n\n00:03.125 --> 00:05.250\ncaption\n", 24)
	if content := renderSubtitleCues(cues); !strings.Contains(content, "00:00:27.125 --> 00:00:29.250\ncaption") {
		t.Fatalf("unexpected timestamp: %s", content)
	}
}
