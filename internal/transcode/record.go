package transcode

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type RecordingEncoder struct {
	config *RecordingConfig
}

func NewRecordingEncoder(config *RecordingConfig) *RecordingEncoder {
	return &RecordingEncoder{
		config: config,
	}
}

func (r *RecordingEncoder) BuildArgs(streamKey string, profile Profile) ([]string, string) {
	if !r.config.Enabled {
		return nil, ""
	}

	timestamp := time.Now().Format("20060102_150405")
	filename := fmt.Sprintf("%s_%s.mp4", streamKey, timestamp)
	filepath := filepath.Join(r.config.OutputDir, streamKey, filename)

	args := []string{
		"-c:v", "libx264",
		"-preset", profile.Preset,
		"-b:v", profile.VideoBitrate,
		"-maxrate", profile.VideoBitrate,
		"-bufsize", profile.VideoBitrate,
		"-g", fmt.Sprintf("%d", profile.FPS*2),
		"-keyint_min", fmt.Sprintf("%d", profile.FPS),
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-b:a", profile.AudioBitrate,
		"-ar", "44100",
		"-ac", "2",
		"-f", "mp4",
		"-movflags", "+faststart",
	}

	return args, filepath
}

func (r *RecordingEncoder) GetOutputDir(streamKey string) string {
	return filepath.Join(r.config.OutputDir, streamKey)
}

func (r *RecordingEncoder) EnsureOutputDir(streamKey string) error {
	dir := r.GetOutputDir(streamKey)
	return os.MkdirAll(dir, 0755)
}

func (r *RecordingEncoder) ListRecordings(streamKey string) ([]RecordingInfo, error) {
	dir := r.GetOutputDir(streamKey)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil, nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	var recordings []RecordingInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if filepath.Ext(entry.Name()) != ".mp4" {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		recordings = append(recordings, RecordingInfo{
			Filename:  entry.Name(),
			FilePath:  filepath.Join(dir, entry.Name()),
			Size:      info.Size(),
			CreatedAt: info.ModTime(),
		})
	}

	return recordings, nil
}

func (r *RecordingEncoder) DeleteRecording(streamKey string, filename string) error {
	filePath := filepath.Join(r.config.OutputDir, streamKey, filename)
	return os.Remove(filePath)
}

func (r *RecordingEncoder) CleanupOldRecordings(streamKey string) error {
	if r.config.RetentionDays <= 0 {
		return nil
	}

	recordings, err := r.ListRecordings(streamKey)
	if err != nil {
		return err
	}

	cutoff := time.Now().AddDate(0, 0, -r.config.RetentionDays)

	for _, rec := range recordings {
		if rec.CreatedAt.Before(cutoff) {
			if err := os.Remove(rec.FilePath); err != nil {
				continue
			}
		}
	}

	return nil
}

type RecordingInfo struct {
	Filename  string
	FilePath  string
	Size      int64
	CreatedAt time.Time
}
