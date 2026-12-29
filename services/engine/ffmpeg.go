package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/pion"
)

// Transcode selects one combined, streamable output per publisher interval.
type Transcode struct {
	Binary, AudioCodec, VideoCodec, Container string
	Width, Height                             int
}

func (f *Transcode) validate(audio, video pion.Format) error {
	if f.Binary == "" {
		f.Binary = "ffmpeg"
	}
	if _, err := exec.LookPath(f.Binary); err != nil {
		return err
	}
	if audio.Container == "rtpdump" || video.Container == "rtpdump" || f.Width < 0 || f.Height < 0 || f.Width > 8192 || f.Height > 8192 || f.Width%2 != 0 || f.Height%2 != 0 || (f.Width == 0) != (f.Height == 0) {
		return errors.New("invalid FFmpeg input or resolution")
	}
	switch f.Container {
	case "webm", "mkv", "mp4":
	default:
		return errors.New("invalid FFmpeg container")
	}
	switch f.VideoCodec {
	case "libvpx", "libvpx-vp9", "libaom-av1", "libx264", "libx265", "copy":
	default:
		return errors.New("invalid FFmpeg video codec")
	}
	if f.AudioCodec != "aac" && f.AudioCodec != "libopus" && f.AudioCodec != "copy" {
		return errors.New("invalid FFmpeg audio codec")
	}
	v := f.VideoCodec
	if v == "copy" {
		v = video.Codec
	}
	a := f.AudioCodec
	if a == "copy" {
		a = audio.Codec
	}
	if f.Width != 0 && f.VideoCodec == "copy" || f.Container == "webm" && (a != "libopus" && a != "opus" || v == "libx264" || v == "libx265" || v == "h264" || v == "h265") ||
		f.Container == "mp4" && (v == "libvpx" || v == "vp8") || f.Container != "mkv" && (a == "pcmu" || a == "pcma" || a == "g722") {
		return errors.New("incompatible FFmpeg settings")
	}
	return nil
}

type cappedOutput struct{ buf bytes.Buffer }

func (o *cappedOutput) Write(b []byte) (int, error) {
	if o.buf.Len()+len(b) > 64<<20 {
		return 0, errors.New("FFmpeg output exceeds segment bound")
	}
	return o.buf.Write(b)
}

func (f Transcode) run(ctx context.Context, tracks []track) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	args := []string{"-nostdin", "-loglevel", "error", "-threads", "2"}
	var out cappedOutput
	cmd := exec.CommandContext(ctx, f.Binary)
	cmd.Stdout = &out
	// Every input is an anonymous pipe. Neither input nor output needs a
	// plaintext temporary file. No filenames or client data enter argv.
	var extra *os.File
	for i, t := range tracks {
		fd := "pipe:0"
		if i == 0 {
			cmd.Stdin = bytes.NewReader(t.data)
		} else {
			r, w, err := os.Pipe()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			defer w.Close()
			cmd.ExtraFiles = []*os.File{r}
			extra = w
			fd = "pipe:3"
			args = append(args, "-itsoffset", strconv.FormatFloat(t.Start.Sub(tracks[0].Start).Seconds(), 'f', 6, 64))
		}
		format := t.Container
		if format == "h265" {
			format = "hevc"
		}
		if format == "alaw" || format == "mulaw" {
			args = append(args, "-ar", "8000", "-ac", "1")
		}
		args = append(args, "-f", format, "-i", fd)
	}
	args = append(args, "-c:v", f.VideoCodec, "-c:a", f.AudioCodec, "-threads", "2")
	if f.Width > 0 {
		args = append(args, "-vf", "scale="+strconv.Itoa(f.Width)+":"+strconv.Itoa(f.Height))
	}
	mux := f.Container
	if mux == "mkv" {
		mux = "matroska"
	}
	if mux == "mp4" {
		args = append(args, "-movflags", "+frag_keyframe+empty_moov+default_base_moof")
	}
	args = append(args, "-f", mux, "pipe:1")
	cmd.Args = append(cmd.Args, args...)
	if extra != nil {
		go func(data []byte) { defer extra.Close(); _, _ = extra.Write(data) }(tracks[1].data)
	}
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.buf.Bytes(), nil
}
