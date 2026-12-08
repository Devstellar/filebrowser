package transcoding

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/ffmpeg"
	"github.com/gtsteffaniak/filebrowser/backend/internal/mediacache"
	"github.com/gtsteffaniak/go-cache/cache"
)

// SubtitleWindowSeconds is the grid used by the player's incremental requests.
const SubtitleWindowSeconds = 12

var subtitleWindows = cache.NewCache[string](time.Hour)

type subtitleJob struct {
	media   mediacache.Key
	dir     string
	start   float64
	outputs []ffmpeg.VODSubtitleOutput
}

func subtitleWindowKey(media mediacache.Key, index int, start int) string {
	return fmt.Sprintf("%s:%d", media.Stream(index), start)
}

func (m *Manager) prepareSubtitleJobLocked(p *producer, realPath string, start float64) *subtitleJob {
	if p.subtitlesDisabled {
		return nil
	}
	var tracks []int
	now := time.Now()
	for _, session := range m.sessions {
		if session.generation != p.generation {
			continue
		}
		for _, lease := range session.clients {
			if lease.subtitle != nil && now.Sub(lease.seen) <= reconnectGrace && !slices.Contains(tracks, *lease.subtitle) {
				tracks = append(tracks, *lease.subtitle)
			}
		}
	}
	if len(tracks) == 0 {
		return nil
	}
	key, err := mediacache.Stat(realPath)
	if err != nil {
		return nil
	}
	slices.Sort(tracks)
	dir, err := os.MkdirTemp(p.jobDir, ".subtitles-")
	if err != nil {
		return nil
	}
	job := &subtitleJob{media: key, dir: dir, start: start}
	for _, track := range tracks {
		job.outputs = append(job.outputs, ffmpeg.VODSubtitleOutput{
			StreamIndex: track,
			Path:        filepath.Join(dir, fmt.Sprintf("%d.vtt", track)),
		})
	}
	return job
}

func (job *subtitleJob) publish(end float64) {
	for _, output := range job.outputs {
		data, err := os.ReadFile(output.Path)
		if err != nil {
			continue
		}
		first := int(math.Ceil(job.start/SubtitleWindowSeconds)) * SubtitleWindowSeconds
		for start := first; float64(start) < end; start += SubtitleWindowSeconds {
			content, _ := subtitleWindow(string(data), 0, start)
			if float64(start+SubtitleWindowSeconds) <= end {
				subtitleWindows.Set(subtitleWindowKey(job.media, output.StreamIndex, start), content)
			}
		}
	}
}

// SelectSubtitle records demand for this playback client. A selection does not
// wake, reposition, or restart the shared AV producer.
func (m *Manager) SelectSubtitle(username, id, client, realPath string, index *int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, err := m.ownedSessionLocked(username, id)
	if err != nil {
		return err
	}
	if realPath != "" && session.realPath != realPath {
		return ErrNotFound
	}
	clientID := normalizeClientID(client)
	lease, ok := session.clients[clientID]
	if !ok {
		return ErrNotFound
	}
	lease.subtitle = index
	session.clients[clientID] = lease
	return nil
}

func (m *Manager) activeSubtitleOutput(username, id string, media mediacache.Key, index, start int) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, err := m.ownedSessionLocked(username, id)
	if err != nil || session.realPath != media.Path {
		return ""
	}
	p := m.producerForGenerationLocked(session.generation)
	if p == nil || p.subtitles == nil || p.subtitles.media != media || float64(start) < p.subtitles.start {
		return ""
	}
	for _, output := range p.subtitles.outputs {
		if output.StreamIndex == index {
			return output.Path
		}
	}
	return ""
}

// ReadSubtitleWindow uses a window already produced by HLS when available. If
// a seek or track switch hits an uncovered window, read only that interval.
func (m *Manager) ReadSubtitleWindow(ctx context.Context, username, id, path string, index, start int) (string, error) {
	media, err := mediacache.Stat(path)
	if err != nil {
		return "", err
	}
	key := subtitleWindowKey(media, index, start)
	if content, ok := subtitleWindows.Get(key); ok {
		return content, nil
	}
	if output := m.activeSubtitleOutput(username, id, media, index, start); output != "" {
		if data, err := os.ReadFile(output); err == nil {
			// A later cue proves that FFmpeg has passed this window. Until
			// then, absence of cues in a growing file proves nothing.
			content, watermark := subtitleWindow(string(data), 0, start)
			if watermark >= float64(start+SubtitleWindowSeconds) {
				subtitleWindows.Set(key, content)
				return content, nil
			}
		}
	}

	m.mu.Lock()
	session, err := m.ownedSessionLocked(username, id)
	if err != nil || session.realPath != path {
		m.mu.Unlock()
		return "", ErrNotFound
	}
	containerStart := session.plan.info.StartTime
	m.mu.Unlock()

	svc := ffmpeg.Get()
	content, err := svc.ExtractSubtitleWindow(ctx, path, index, containerStart+float64(start), SubtitleWindowSeconds)
	if err != nil {
		return "", err
	}
	content, _ = subtitleWindow(content, float64(start), start)
	subtitleWindows.Set(key, content)
	return content, nil
}

var subtitleTiming = regexp.MustCompile(`(?m)^([0-9:.]+) --> ([0-9:.]+)([^\n]*)$`)

func subtitleTimestamp(value string) float64 {
	var timestamp float64
	for _, part := range strings.Split(value, ":") {
		number, _ := strconv.ParseFloat(part, 64)
		timestamp = timestamp*60 + number
	}
	return timestamp
}

func formatSubtitleTimestamp(value float64) string {
	ms := int64(math.Round(value * 1000))
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func subtitleWindow(content string, offset float64, start int) (string, float64) {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	end := float64(start + SubtitleWindowSeconds)
	var watermark float64
	for block := range strings.SplitSeq(strings.ReplaceAll(content, "\r\n", "\n"), "\n\n") {
		loc := subtitleTiming.FindStringSubmatchIndex(block)
		if loc == nil {
			continue
		}
		from := subtitleTimestamp(block[loc[2]:loc[3]]) + offset
		to := subtitleTimestamp(block[loc[4]:loc[5]]) + offset
		watermark = max(watermark, from)
		if from < float64(start) || from >= end || to <= from {
			continue
		}
		fmt.Fprintf(&b, "%s --> %s%s\n\n", formatSubtitleTimestamp(from), formatSubtitleTimestamp(to), strings.TrimRight(block[loc[6]:], "\n"))
	}
	return b.String(), watermark
}
