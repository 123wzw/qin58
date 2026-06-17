package hls

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const (
	m3u8Header      = "#EXTM3U"
	m3u8Version     = "#EXT-X-VERSION:7"
	m3u8TargetDur   = "#EXT-X-TARGETDURATION:%.1f"
	m3u8MediaSeq    = "#EXT-X-MEDIA-SEQUENCE:%d"
	m3u8DiscontSeq  = "#EXT-X-DISCONTINUITY-SEQUENCE:%d"
	m3u8Inf         = "#EXTINF:%.6f,"
	m3u8ByteRange   = "#EXT-X-BYTERANGE:%d@%d"
	m3u8Discont     = "#EXT-X-DISCONTINUITY"
	m3u8Endlist     = "#EXT-X-ENDLIST"
	m3u8Independent = "#EXT-X-INDEPENDENT-SEGMENTS"
	m3u8Part        = "#EXT-X-PART:DURATION=%.6f,URI=\"%s\"%s"
	m3u8PreloadHint = "#EXT-X-PRELOAD-HINT:TYPE=%s,URI=\"%s\"%s"
	m3u8PartInf     = "#EXT-X-PART-INF:PART-TARGET=%.3f"
)

type PlaylistGenerator struct {
	config *Config
}

func NewPlaylistGenerator(config *Config) *PlaylistGenerator {
	return &PlaylistGenerator{
		config: config,
	}
}

func (g *PlaylistGenerator) GenerateMasterPlaylist(stream *Stream) string {
	var sb strings.Builder

	sb.WriteString(m3u8Header)
	sb.WriteString("\n")
	sb.WriteString(m3u8Version)
	sb.WriteString("\n")

	for _, q := range stream.Qualities() {
		bandwidth := q.Bandwidth
		if bandwidth == 0 {
			bandwidth = parseBitrate(q.VideoBitrate) + parseBitrate(q.AudioBitrate)
		}

		codecs := q.Codecs
		if codecs == "" {
			codecs = "avc1.4d401f,mp4a.40.2"
		}

		resolution := ""
		if q.Width > 0 && q.Height > 0 {
			resolution = fmt.Sprintf(",RESOLUTION=%dx%d", q.Width, q.Height)
		}

		frameRate := ""
		if q.FPS > 0 {
			frameRate = fmt.Sprintf(",FRAME-RATE=%.3f", float64(q.FPS))
		}

		sb.WriteString(fmt.Sprintf(
			"#EXT-X-STREAM-INF:BANDWIDTH=%d,CODECS=\"%s\"%s%s\n",
			bandwidth, codecs, resolution, frameRate,
		))
		sb.WriteString(fmt.Sprintf("%s/index.m3u8\n", q.Name))
	}

	return sb.String()
}

func (g *PlaylistGenerator) GenerateMediaPlaylist(stream *Stream, quality string) string {
	var sb strings.Builder

	segments := stream.GetSegments(quality)
	mediaSeq := stream.GetMediaSequence(quality)
	discontSeq := stream.GetDiscontinuitySequence(quality)

	sb.WriteString(m3u8Header)
	sb.WriteString("\n")
	sb.WriteString(m3u8Version)
	sb.WriteString("\n")

	if g.config.LLHLS.Enabled {
		sb.WriteString(fmt.Sprintf(m3u8PartInf, g.config.LLHLS.PartDuration))
		sb.WriteString("\n")
	}

	sb.WriteString(fmt.Sprintf(m3u8TargetDur, g.config.SegmentDuration))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8MediaSeq, mediaSeq))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8DiscontSeq, discontSeq))
	sb.WriteString("\n")
	sb.WriteString(m3u8Independent)
	sb.WriteString("\n")

	for _, seg := range segments {
		if seg.Discontinuity {
			sb.WriteString(m3u8Discont)
			sb.WriteString("\n")
		}

		sb.WriteString(fmt.Sprintf(m3u8Inf, seg.Duration))
		sb.WriteString("\n")

		filename := filepath.Base(seg.Path)
		sb.WriteString(filename)
		sb.WriteString("\n")
	}

	if g.config.LLHLS.Enabled {
		parts := stream.GetParts(quality)
		if len(parts) > 0 {
			latestSeg := stream.GetLatestSegment(quality)
			currentSegNum := -1
			if latestSeg != nil {
				currentSegNum = latestSeg.Number
			}

			for _, part := range parts {
				if part.SegmentNum == currentSegNum {
					byteRange := ""
					if part.ByteRangeEnd > 0 {
						byteRange = fmt.Sprintf(",BYTERANGE=\"%d@%d\"",
							part.ByteRangeEnd-part.ByteRangeStart,
							part.ByteRangeStart)
					}
					sb.WriteString(fmt.Sprintf(m3u8Part,
						part.Duration,
						fmt.Sprintf("segment_%03d.ts", part.SegmentNum),
						byteRange,
					))
					sb.WriteString("\n")
				}
			}

			if g.config.LLHLS.PreloadHint {
				nextSegNum := currentSegNum + 1
				nextPart := stream.GetLatestPart(quality)
				if nextPart != nil {
					byteRange := fmt.Sprintf(",BYTERANGE-START=%d", nextPart.ByteRangeEnd+1)
					sb.WriteString(fmt.Sprintf(m3u8PreloadHint,
						"PART",
						fmt.Sprintf("segment_%03d.ts", nextSegNum),
						byteRange,
					))
					sb.WriteString("\n")
				}
			}
		}
	}

	if stream.State() == StateStopped {
		sb.WriteString(m3u8Endlist)
		sb.WriteString("\n")
	}

	return sb.String()
}

func (g *PlaylistGenerator) GenerateLLHLSPlaylist(stream *Stream, quality string, lowLatency bool) string {
	if !lowLatency || !g.config.LLHLS.Enabled {
		return g.GenerateMediaPlaylist(stream, quality)
	}

	var sb strings.Builder

	segments := stream.GetSegments(quality)
	parts := stream.GetParts(quality)
	mediaSeq := stream.GetMediaSequence(quality)
	discontSeq := stream.GetDiscontinuitySequence(quality)

	sb.WriteString(m3u8Header)
	sb.WriteString("\n")
	sb.WriteString(m3u8Version)
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8PartInf, g.config.LLHLS.PartDuration))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8TargetDur, g.config.SegmentDuration))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8MediaSeq, mediaSeq))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8DiscontSeq, discontSeq))
	sb.WriteString("\n")
	sb.WriteString(m3u8Independent)
	sb.WriteString("\n")

	if len(segments) > 1 {
		for i := 0; i < len(segments)-1; i++ {
			seg := segments[i]
			if seg.Discontinuity {
				sb.WriteString(m3u8Discont)
				sb.WriteString("\n")
			}
			sb.WriteString(fmt.Sprintf(m3u8Inf, seg.Duration))
			sb.WriteString("\n")
			sb.WriteString(fmt.Sprintf("segment_%03d.ts\n", seg.Number))
		}
	}

	if len(segments) > 0 {
		latestSeg := segments[len(segments)-1]
		segParts := make([]*Part, 0)
		for _, p := range parts {
			if p.SegmentNum == latestSeg.Number {
				segParts = append(segParts, p)
			}
		}

		if len(segParts) > 0 {
			if latestSeg.Discontinuity {
				sb.WriteString(m3u8Discont)
				sb.WriteString("\n")
			}

			sb.WriteString(fmt.Sprintf(m3u8Inf, latestSeg.Duration))
			sb.WriteString("\n")
			sb.WriteString(fmt.Sprintf("segment_%03d.ts\n", latestSeg.Number))

			for _, part := range segParts {
				byteRange := ""
				if part.ByteRangeEnd > part.ByteRangeStart {
					byteRange = fmt.Sprintf(",BYTERANGE=\"%d@%d\"",
						part.ByteRangeEnd-part.ByteRangeStart,
						part.ByteRangeStart)
				}
				sb.WriteString(fmt.Sprintf(m3u8Part,
					part.Duration,
					fmt.Sprintf("segment_%03d.ts", latestSeg.Number),
					byteRange,
				))
				sb.WriteString("\n")
			}

			if g.config.LLHLS.PreloadHint {
				nextSegNum := latestSeg.Number + 1
				latestPart := segParts[len(segParts)-1]
				byteRange := fmt.Sprintf(",BYTERANGE-START=%d", latestPart.ByteRangeEnd+1)
				sb.WriteString(fmt.Sprintf(m3u8PreloadHint,
					"PART",
					fmt.Sprintf("segment_%03d.ts", nextSegNum),
					byteRange,
				))
				sb.WriteString("\n")
			}
		}
	}

	if stream.State() == StateStopped {
		sb.WriteString(m3u8Endlist)
		sb.WriteString("\n")
	}

	return sb.String()
}

func (g *PlaylistGenerator) GenerateCachedPlaylist(stream *Stream, quality string) (string, time.Time, bool) {
	gop := stream.GetGOPCache(quality)
	if gop == nil {
		return "", time.Time{}, false
	}

	var sb strings.Builder

	sb.WriteString(m3u8Header)
	sb.WriteString("\n")
	sb.WriteString(m3u8Version)
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8TargetDur, g.config.SegmentDuration))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf(m3u8MediaSeq, gop.StartSeq))
	sb.WriteString("\n")
	sb.WriteString(m3u8Independent)
	sb.WriteString("\n")

	var totalDuration float64
	for _, seg := range gop.Segments {
		sb.WriteString(fmt.Sprintf(m3u8Inf, seg.Duration))
		sb.WriteString("\n")
		sb.WriteString(fmt.Sprintf("segment_%03d.ts\n", seg.Number))
		totalDuration += seg.Duration
	}

	cacheTime := time.Now().Add(-time.Duration(totalDuration * float64(time.Second)))

	return sb.String(), cacheTime, true
}

func parseBitrate(bitrate string) int {
	if bitrate == "" {
		return 0
	}

	multiplier := 1
	br := strings.ToLower(bitrate)

	if strings.HasSuffix(br, "k") {
		multiplier = 1000
		br = strings.TrimSuffix(br, "k")
	} else if strings.HasSuffix(br, "m") {
		multiplier = 1000000
		br = strings.TrimSuffix(br, "m")
	}

	var value int
	fmt.Sscanf(br, "%d", &value)

	return value * multiplier
}

func ParseSegmentNumber(filename string) (int, bool) {
	var num int
	n, err := fmt.Sscanf(filename, "segment_%d.ts", &num)
	if err != nil || n != 1 {
		return 0, false
	}
	return num, true
}
