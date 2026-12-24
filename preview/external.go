package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Maderaojen/specula/deps"
	"github.com/Maderaojen/specula/internal/msg"
)

// toolTime is how long an outside program may take; tests shorten it.
var toolTime = 30 * time.Second

// runTool runs an outside program for a preview, with a time limit, and
// returns its output capped at limit bytes.
func runTool(ctx context.Context, limit int64, name string, args ...string) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, toolTime)
	defer cancel()
	cmd := exec.CommandContext(ctx, deps.Resolve(name), args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &capped{w: &out, left: limit}
	cmd.Stderr = &capped{w: &errb, left: 4096}
	err := cmd.Run()
	cut := int64(out.Len()) >= limit
	if err != nil && !cut {
		why := strings.TrimSpace(errb.String())
		if ctx.Err() != nil {
			why = msg.T("preview.timeout")
		}
		return nil, false, msg.Errorf("preview.tool_failed", name, err, why)
	}
	return out.Bytes(), cut, nil
}

// capped stops writing after left bytes but keeps the command running.
type capped struct {
	w    *bytes.Buffer
	left int64
}

func (c *capped) Write(p []byte) (int, error) {
	n := len(p)
	if c.left <= 0 {
		return n, nil
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	c.w.Write(p)
	c.left -= int64(len(p))
	return n, nil
}

// pdfPreviewer shows a PDF's text with poppler's pdftotext.
type pdfPreviewer struct{}

func (pdfPreviewer) Name() string      { return "PDF" }
func (pdfPreviewer) Match(f File) bool { return bytes.HasPrefix(f.Head, []byte("%PDF-")) }
func (pdfPreviewer) Deps() []Dep {
	return []Dep{{Program: "pdftotext", Package: "poppler-utils"}, {Program: "pdfinfo", Package: "poppler-utils"}}
}

func (pdfPreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	var info []string
	if lim.Lines > 0 {
		// Only the start is wanted: the first pages hold it, unless they
		// have no text.
		out, _, err := runTool(ctx, lim.TextBytes, "pdftotext", "-l", "3", "-layout", "-enc", "UTF-8", f.Path, "-")
		lines := squeezeBlank(SplitLines(strings.ReplaceAll(string(out), "\f", "\n")))
		if err == nil && strings.TrimSpace(strings.Join(lines, "")) != "" {
			return cutLines(Result{Kind: KindText, Format: "PDF", Lines: lines, Truncated: true, Aligned: true, Note: msg.T("preview.pdf_note")}, lim), nil
		}
	} else if out, _, err := runTool(ctx, 64<<10, "pdfinfo", f.Path); err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			k, v, ok := strings.Cut(l, ":")
			v = strings.TrimSpace(v)
			if !ok || v == "" {
				continue
			}
			label := map[string]string{"Title": "info.title", "Author": "info.author", "Pages": "info.pages", "Creator": "info.creator", "Page size": "info.page_size"}[k]
			if label != "" {
				info = append(info, fact(label, Clean(v)))
			}
		}
	}
	out, cut, err := runTool(ctx, lim.TextBytes, "pdftotext", "-layout", "-enc", "UTF-8", f.Path, "-")
	if err != nil {
		return Result{}, err
	}
	// pdftotext marks page breaks with form feeds.
	text := strings.ReplaceAll(string(out), "\f", "\n"+msg.T("preview.page_break")+"\n")
	lines := squeezeBlank(SplitLines(text))
	r := Result{Kind: KindText, Format: "PDF", Lines: lines, Info: info, Truncated: cut, Aligned: true,
		Note: msg.T("preview.pdf_note")}
	if strings.TrimSpace(text) == "" {
		r.Note = msg.T("preview.pdf_scanned")
	}
	return cutLines(r, lim), nil
}

// docPreviewer shows the text of old binary Word files with antiword.
type docPreviewer struct{}

func (docPreviewer) Name() string { return msg.T("preview.doc") }
func (docPreviewer) Deps() []Dep {
	if runtime.GOOS == "darwin" {
		return []Dep{{Program: "textutil"}} // part of macOS; Homebrew has no antiword
	}
	return []Dep{{Program: "antiword", Package: "antiword"}}
}
func (docPreviewer) Match(f File) bool {
	// The OLE2 compound file signature, with the .doc name.
	return f.Ext == ".doc" && bytes.HasPrefix(f.Head, []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"))
}

func (docPreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	if lim.Lines > 0 && runtime.GOOS != "darwin" {
		// antiword is old and no longer looked after: it only gets files the
		// person opens, not each one the cursor passes in a list.
		return Result{Kind: KindInfo, Format: msg.T("preview.doc"), Note: msg.T("preview.doc_open")}, nil
	}
	command := []string{"antiword", "-m", "UTF-8.txt", "-w", "0"}
	if runtime.GOOS == "darwin" {
		command = []string{"textutil", "-convert", "txt", "-encoding", "UTF-8", "-stdout"}
	}
	out, cut, err := runTool(ctx, lim.TextBytes, command[0], append(command[1:], f.Path)...)
	if err != nil {
		return Result{}, err
	}
	return cutLines(Result{Kind: KindText, Format: msg.T("preview.doc"), Lines: squeezeBlank(SplitLines(string(out))), Truncated: cut,
		Note: msg.T("preview.doc_note")}, lim), nil
}

// mediaPreviewer describes audio and video with ffprobe: length,
// resolution, codecs. Playing them is out of a terminal's reach.
type mediaPreviewer struct{}

func (mediaPreviewer) Name() string { return msg.T("preview.media") }
func (mediaPreviewer) Deps() []Dep  { return []Dep{{Program: "ffprobe", Package: "ffmpeg"}} }
func (mediaPreviewer) Match(f File) bool {
	// .ts is also TypeScript: an MPEG transport stream is binary.
	if f.Ext == ".ts" && LooksText(f.Head) {
		return false
	}
	return hasExt(f, ".mp4", ".m4v", ".mov", ".mkv", ".avi", ".wmv", ".webm", ".flv", ".ts", ".m2ts",
		".mp3", ".m4a", ".aac", ".flac", ".wav", ".ogg", ".opus", ".wma")
}

func (mediaPreviewer) Preview(ctx context.Context, f File, _ Limits) (Result, error) {
	out, _, err := runTool(ctx, 1<<20, "ffprobe", "-v", "error",
		"-protocol_whitelist", "file", // never what a playlist names on the network
		"-print_format", "json", "-show_format", "-show_streams", f.Path)
	if err != nil {
		return Result{}, err
	}
	var probe struct {
		Format struct {
			FormatLongName string            `json:"format_long_name"`
			Duration       string            `json:"duration"`
			BitRate        string            `json:"bit_rate"`
			Tags           map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			CodecType     string            `json:"codec_type"`
			CodecLongName string            `json:"codec_long_name"`
			Width         int               `json:"width"`
			Height        int               `json:"height"`
			FrameRate     string            `json:"avg_frame_rate"`
			Channels      int               `json:"channels"`
			SampleRate    string            `json:"sample_rate"`
			Tags          map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &probe); err != nil {
		return Result{}, err
	}
	info := []string{fact("info.format", Clean(probe.Format.FormatLongName))}
	if d, err := strconv.ParseFloat(probe.Format.Duration, 64); err == nil {
		info = append(info, fact("info.duration", (time.Duration(d)*time.Second).Round(time.Second).String()))
	}
	if br, err := strconv.Atoi(probe.Format.BitRate); err == nil && br > 0 {
		info = append(info, fact("info.bitrate", fmt.Sprintf("%d kb/s", br/1000)))
	}
	for _, k := range []string{"title", "artist", "album", "creation_time"} {
		if v := probe.Format.Tags[k]; v != "" {
			label := map[string]string{"title": "info.title", "artist": "info.artist", "album": "info.album", "creation_time": "info.created"}[k]
			info = append(info, fact(label, Clean(v)))
		}
	}
	for _, s := range probe.Streams {
		lang := s.Tags["language"]
		switch s.CodecType {
		case "video":
			fps := ""
			if a, b, ok := strings.Cut(s.FrameRate, "/"); ok {
				n, _ := strconv.ParseFloat(a, 64)
				d, _ := strconv.ParseFloat(b, 64)
				if d > 0 && n > 0 {
					fps = msg.T("info.fps", n/d)
				}
			}
			info = append(info, fact("info.video", msg.T("info.video_value", s.Width, s.Height, fps, Clean(s.CodecLongName))))
		case "audio":
			info = append(info, fact("info.audio", msg.T("info.audio_value", Clean(s.CodecLongName), s.Channels, Clean(s.SampleRate), Clean(lang))))
		case "subtitle":
			info = append(info, fact("info.subtitle", Clean(s.CodecLongName+" "+lang)))
		}
	}
	return Result{Kind: KindInfo, Format: msg.T("preview.media"), Info: info, Note: msg.T("preview.media_note")}, nil
}
