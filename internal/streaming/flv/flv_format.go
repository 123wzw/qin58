package flv

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"unsafe"
)

const (
	FLVHeaderSize      = 9
	FLVTagHeaderSize   = 11
	FLVTagTrailerSize  = 4

	FLVTagTypeAudio    = 8
	FLVTagTypeVideo    = 9
	FLVTagTypeScript   = 18

	AVCKeyFrame        = 1
	AVCInterFrame      = 2
	AVCDisposable      = 3
	AVCGeneratedKey    = 4
	AVCInfoFrame       = 5

	AVCPacketTypeSeqHeader = 0
	AVCPacketTypeNALU      = 1
	AVCPacketTypeEndSeq    = 2

	AudioAAC           = 10
	AudioAACSeqHeader  = 0
	AudioAACRaw        = 1

	AudioRate5512  = 0
	AudioRate11025 = 1
	AudioRate22050 = 2
	AudioRate44100 = 3

	AudioBit8  = 0
	AudioBit16 = 1

	AudioMono   = 0
	AudioStereo = 1
)

type FLVHeader struct {
	Signature  [3]byte
	Version    uint8
	Flags      uint8
	DataOffset uint32
}

type FLVTagHeader struct {
	TagType           uint8
	DataSize          uint32
	Timestamp         uint32
	TimestampExtended uint8
	StreamID          uint24
}

type uint24 struct {
	value uint32
}

func (u *uint24) Read(buf []byte) {
	u.value = uint32(buf[0])<<16 | uint32(buf[1])<<8 | uint32(buf[2])
}

func (u *uint24) Write(buf []byte) {
	buf[0] = byte(u.value >> 16)
	buf[1] = byte(u.value >> 8)
	buf[2] = byte(u.value)
}

func (u *uint24) Uint32() uint32 {
	return u.value
}

func (u *uint24) Set(v uint32) {
	u.value = v & 0xFFFFFF
}

type FLVTag struct {
	Header      FLVTagHeader
	Data        []byte
	Timestamp   uint32
	IsKeyFrame  bool
	IsSeqHeader bool
}

type VideoTagData struct {
	FrameType       uint8
	CodecID         uint8
	AVCPacketType   uint8
	CompositionTime int32
	Data            []byte
}

type AudioTagData struct {
	SoundFormat   uint8
	SoundRate     uint8
	SoundSize     uint8
	SoundType     uint8
	AACPacketType uint8
	Data          []byte
}

func NewFLVHeader(hasAudio, hasVideo bool) []byte {
	header := make([]byte, FLVHeaderSize)
	header[0] = 'F'
	header[1] = 'L'
	header[2] = 'V'
	header[3] = 1
	flags := uint8(0)
	if hasVideo {
		flags |= 0x01
	}
	if hasAudio {
		flags |= 0x04
	}
	header[4] = flags
	binary.BigEndian.PutUint32(header[5:9], 9)
	return header
}

func NewFLVTagTrailer(prevTagSize uint32) []byte {
	trailer := make([]byte, FLVTagTrailerSize)
	binary.BigEndian.PutUint32(trailer, prevTagSize)
	return trailer
}

func ParseFLVHeader(r io.Reader) (*FLVHeader, error) {
	buf := make([]byte, FLVHeaderSize)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}

	if buf[0] != 'F' || buf[1] != 'L' || buf[2] != 'V' {
		return nil, errors.New("invalid FLV signature")
	}

	return &FLVHeader{
		Signature:  [3]byte{buf[0], buf[1], buf[2]},
		Version:    buf[3],
		Flags:      buf[4],
		DataOffset: binary.BigEndian.Uint32(buf[5:9]),
	}, nil
}

func ParseFLVTag(r io.Reader) (*FLVTag, error) {
	headerBuf := make([]byte, FLVTagHeaderSize)
	if _, err := io.ReadFull(r, headerBuf); err != nil {
		return nil, err
	}

	tag := &FLVTag{}
	tag.Header.TagType = headerBuf[0]
	tag.Header.DataSize = uint32(headerBuf[1])<<16 | uint32(headerBuf[2])<<8 | uint32(headerBuf[3])
	tag.Header.Timestamp = uint32(headerBuf[4])<<16 | uint32(headerBuf[5])<<8 | uint32(headerBuf[6])
	tag.Header.TimestampExtended = headerBuf[7]
	tag.Header.StreamID.Read(headerBuf[8:11])

	tag.Timestamp = uint32(tag.Header.TimestampExtended)<<24 | tag.Header.Timestamp

	data := make([]byte, tag.Header.DataSize)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	tag.Data = data

	switch tag.Header.TagType {
	case FLVTagTypeVideo:
		tag.IsKeyFrame = (data[0] >> 4) == AVCKeyFrame
		if len(data) > 1 {
			tag.IsSeqHeader = data[1] == AVCPacketTypeSeqHeader
		}
	case FLVTagTypeAudio:
		if len(data) > 1 {
			tag.IsSeqHeader = data[1] == AudioAACSeqHeader
		}
	}

	trailerBuf := make([]byte, FLVTagTrailerSize)
	_, _ = io.ReadFull(r, trailerBuf)

	return tag, nil
}

func ParseVideoTagData(data []byte) (*VideoTagData, error) {
	if len(data) < 2 {
		return nil, errors.New("video data too short")
	}

	vt := &VideoTagData{
		FrameType: data[0] >> 4,
		CodecID:   data[0] & 0x0F,
	}

	if vt.CodecID == 7 {
		if len(data) < 5 {
			return nil, errors.New("AVC data too short")
		}
		vt.AVCPacketType = data[1]
		vt.CompositionTime = int32(uint32(data[2])<<16 | uint32(data[3])<<8 | uint32(data[4]))
		if vt.CompositionTime&0x800000 != 0 {
			vt.CompositionTime |= ^0x7FFFFF
		}
		vt.Data = data[5:]
	} else {
		vt.Data = data[1:]
	}

	return vt, nil
}

func ParseAudioTagData(data []byte) (*AudioTagData, error) {
	if len(data) < 1 {
		return nil, errors.New("audio data too short")
	}

	at := &AudioTagData{
		SoundFormat: data[0] >> 4,
		SoundRate:   (data[0] >> 2) & 0x03,
		SoundSize:   (data[0] >> 1) & 0x01,
		SoundType:   data[0] & 0x01,
	}

	if at.SoundFormat == AudioAAC {
		if len(data) < 2 {
			return nil, errors.New("AAC data too short")
		}
		at.AACPacketType = data[1]
		at.Data = data[2:]
	} else {
		at.Data = data[1:]
	}

	return at, nil
}

func BuildVideoTag(frameType uint8, packetType uint8, compositionTime int32, data []byte, timestamp uint32) []byte {
	tagData := make([]byte, 5+len(data))
	tagData[0] = (frameType << 4) | 7
	tagData[1] = packetType
	tagData[2] = byte(compositionTime >> 16)
	tagData[3] = byte(compositionTime >> 8)
	tagData[4] = byte(compositionTime)
	copy(tagData[5:], data)

	return BuildFLVTag(FLVTagTypeVideo, tagData, timestamp)
}

func BuildAudioTag(audioFormat uint8, packetType uint8, data []byte, timestamp uint32) []byte {
	flags := byte(audioFormat<<4) | byte(AudioRate44100<<2) | byte(AudioBit16<<1) | byte(AudioStereo)
	tagData := make([]byte, 2+len(data))
	tagData[0] = flags
	tagData[1] = packetType
	copy(tagData[2:], data)

	return BuildFLVTag(FLVTagTypeAudio, tagData, timestamp)
}

func BuildFLVTag(tagType uint8, data []byte, timestamp uint32) []byte {
	tagSize := FLVTagHeaderSize + len(data) + FLVTagTrailerSize
	buf := make([]byte, tagSize)

	buf[0] = tagType
	buf[1] = byte(len(data) >> 16)
	buf[2] = byte(len(data) >> 8)
	buf[3] = byte(len(data))
	buf[4] = byte(timestamp >> 16)
	buf[5] = byte(timestamp >> 8)
	buf[6] = byte(timestamp)
	buf[7] = byte(timestamp >> 24)

	streamID := &uint24{}
	streamID.Set(0)
	streamID.Write(buf[8:11])

	copy(buf[11:], data)

	prevTagSize := FLVTagHeaderSize + len(data)
	binary.BigEndian.PutUint32(buf[FLVTagHeaderSize+len(data):], uint32(prevTagSize))

	return buf
}

func BuildScriptTag(onMetaData map[string]interface{}, timestamp uint32) []byte {
	data := BuildAMF0ScriptData(onMetaData)
	return BuildFLVTag(FLVTagTypeScript, data, timestamp)
}

func BuildAMF0ScriptData(data map[string]interface{}) []byte {
	buf := make([]byte, 0)

	buf = append(buf, BuildAMF0String("onMetaData")...)
	buf = append(buf, BuildAMF0ECMAArray(data)...)

	return buf
}

func BuildAMF0String(s string) []byte {
	buf := make([]byte, 3)
	buf[0] = 2
	binary.BigEndian.PutUint16(buf[1:3], uint16(len(s)))
	buf = append(buf, []byte(s)...)
	return buf
}

func BuildAMF0Number(n float64) []byte {
	buf := make([]byte, 9)
	buf[0] = 0
	binary.BigEndian.PutUint64(buf[1:], math.Float64bits(n))
	return buf
}

func BuildAMF0Boolean(b bool) []byte {
	buf := make([]byte, 2)
	buf[0] = 1
	if b {
		buf[1] = 1
	} else {
		buf[1] = 0
	}
	return buf
}

func BuildAMF0ECMAArray(data map[string]interface{}) []byte {
	buf := make([]byte, 5)
	buf[0] = 8
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(data)))

	for k, v := range data {
		keyLen := make([]byte, 2)
		binary.BigEndian.PutUint16(keyLen, uint16(len(k)))
		buf = append(buf, keyLen...)
		buf = append(buf, []byte(k)...)

		switch val := v.(type) {
		case float64:
			buf = append(buf, BuildAMF0Number(val)[1:]...)
		case int:
			buf = append(buf, BuildAMF0Number(float64(val))[1:]...)
		case string:
			str := BuildAMF0String(val)
			buf = append(buf, str[0])
			buf = append(buf, str[1:]...)
		case bool:
			buf = append(buf, BuildAMF0Boolean(val)[1:]...)
		}
	}

	buf = append(buf, 0, 0, 9)

	return buf
}

func BuildDefaultMetaData(width, height int, videoBitrate, audioBitrate int, fps float64) map[string]interface{} {
	return map[string]interface{}{
		"width":         float64(width),
		"height":        float64(height),
		"videodatarate": float64(videoBitrate),
		"audiodatarate": float64(audioBitrate),
		"framerate":     fps,
		"videocodecid":  float64(7),
		"audiocodecid":  float64(10),
		"duration":      float64(0),
		"canSeekToEnd":  false,
	}
}

func float64ToUint64(f float64) uint64 {
	return *(*uint64)(unsafe.Pointer(&f))
}
