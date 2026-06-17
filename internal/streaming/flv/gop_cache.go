package flv

import (
	"sync"
	"time"
)

type GOPCache struct {
	mu                  sync.RWMutex
	maxGOPs             int
	gops                []*GOP
	videoSeqHdr         []byte
	audioSeqHdr         []byte
	scriptData          []byte
	cachedInitialBuffer []byte
	bufferDirty         bool
	headerDirty         bool
	cachedHeader        []byte
}

type GOP struct {
	KeyFrame   *FLVTag
	Tags       []*CachedTag
	StartTime  uint32
	EndTime    uint32
	Size       int
	CreatedAt  time.Time
}

type CachedTag struct {
	TagType   uint8
	Data      []byte
	Timestamp uint32
	Size      int
}

func NewGOPCache(maxGOPs int) *GOPCache {
	return &GOPCache{
		maxGOPs: maxGOPs,
		gops:    make([]*GOP, 0, maxGOPs),
	}
}

func (c *GOPCache) SetVideoSeqHeader(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.videoSeqHdr = make([]byte, len(data))
	copy(c.videoSeqHdr, data)
	c.bufferDirty = true
	c.headerDirty = true
}

func (c *GOPCache) SetAudioSeqHeader(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.audioSeqHdr = make([]byte, len(data))
	copy(c.audioSeqHdr, data)
	c.bufferDirty = true
	c.headerDirty = true
}

func (c *GOPCache) SetScriptData(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scriptData = make([]byte, len(data))
	copy(c.scriptData, data)
	c.bufferDirty = true
	c.headerDirty = true
}

func (c *GOPCache) GetVideoSeqHeader() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.videoSeqHdr
}

func (c *GOPCache) GetAudioSeqHeader() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.audioSeqHdr
}

func (c *GOPCache) GetScriptData() []byte {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.scriptData
}

func (c *GOPCache) AddTag(tag *FLVTag) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cachedTag := &CachedTag{
		TagType:   tag.Header.TagType,
		Data:      make([]byte, len(tag.Data)),
		Timestamp: tag.Timestamp,
		Size:      len(tag.Data) + FLVTagHeaderSize + FLVTagTrailerSize,
	}
	copy(cachedTag.Data, tag.Data)

	if tag.Header.TagType == FLVTagTypeVideo && tag.IsKeyFrame {
		gop := &GOP{
			KeyFrame:  tag,
			Tags:      []*CachedTag{cachedTag},
			StartTime: tag.Timestamp,
			EndTime:   tag.Timestamp,
			Size:      cachedTag.Size,
			CreatedAt: time.Now(),
		}

		c.gops = append(c.gops, gop)
		if len(c.gops) > c.maxGOPs {
			c.gops = c.gops[1:]
		}
	} else {
		if len(c.gops) > 0 {
			lastGOP := c.gops[len(c.gops)-1]
			lastGOP.Tags = append(lastGOP.Tags, cachedTag)
			if tag.Timestamp > lastGOP.EndTime {
				lastGOP.EndTime = tag.Timestamp
			}
			lastGOP.Size += cachedTag.Size
		}
	}

	c.bufferDirty = true
}

func (c *GOPCache) GetAllTags() []*CachedTag {
	c.mu.RLock()
	defer c.mu.RUnlock()

	tags := make([]*CachedTag, 0)
	for _, gop := range c.gops {
		tags = append(tags, gop.Tags...)
	}
	return tags
}

func (c *GOPCache) GetLatestGOP() *GOP {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if len(c.gops) == 0 {
		return nil
	}
	return c.gops[len(c.gops)-1]
}

func (c *GOPCache) GetGOPCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.gops)
}

func (c *GOPCache) GetTotalSize() int {
	c.mu.RLock()
	defer c.mu.RUnlock()

	size := 0
	for _, gop := range c.gops {
		size += gop.Size
	}
	return size
}

func (c *GOPCache) GetDuration() uint32 {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if len(c.gops) == 0 {
		return 0
	}
	first := c.gops[0]
	last := c.gops[len(c.gops)-1]
	return last.EndTime - first.StartTime
}

func (c *GOPCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.gops = c.gops[:0]
	c.videoSeqHdr = nil
	c.audioSeqHdr = nil
	c.scriptData = nil
	c.bufferDirty = true
	c.headerDirty = true
	c.cachedInitialBuffer = nil
	c.cachedHeader = nil
}

func (c *GOPCache) HasHeaders() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.videoSeqHdr != nil && c.audioSeqHdr != nil
}

func (c *GOPCache) BuildInitialHeader() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.headerDirty && c.cachedHeader != nil {
		result := make([]byte, len(c.cachedHeader))
		copy(result, c.cachedHeader)
		return result
	}

	result := make([]byte, 0)

	flvHeader := NewFLVHeader(true, true)
	result = append(result, flvHeader...)

	prevTagSize0 := NewFLVTagTrailer(0)
	result = append(result, prevTagSize0...)

	if c.scriptData != nil {
		result = append(result, c.scriptData...)
	}

	if c.videoSeqHdr != nil {
		result = append(result, c.videoSeqHdr...)
	}

	if c.audioSeqHdr != nil {
		result = append(result, c.audioSeqHdr...)
	}

	c.cachedHeader = make([]byte, len(result))
	copy(c.cachedHeader, result)
	c.headerDirty = false

	return result
}

func (c *GOPCache) BuildInitialBuffer() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.bufferDirty && c.cachedInitialBuffer != nil {
		result := make([]byte, len(c.cachedInitialBuffer))
		copy(result, c.cachedInitialBuffer)
		return result
	}

	result := make([]byte, 0)

	flvHeader := NewFLVHeader(true, true)
	result = append(result, flvHeader...)

	prevTagSize0 := NewFLVTagTrailer(0)
	result = append(result, prevTagSize0...)

	if c.scriptData != nil {
		result = append(result, c.scriptData...)
	}

	if c.videoSeqHdr != nil {
		result = append(result, c.videoSeqHdr...)
	}

	if c.audioSeqHdr != nil {
		result = append(result, c.audioSeqHdr...)
	}

	for _, gop := range c.gops {
		for _, tag := range gop.Tags {
			tagBytes := BuildFLVTag(tag.TagType, tag.Data, tag.Timestamp)
			result = append(result, tagBytes...)
		}
	}

	c.cachedInitialBuffer = make([]byte, len(result))
	copy(c.cachedInitialBuffer, result)
	c.bufferDirty = false

	return result
}

func (c *GOPCache) GetTagsAfter(startTime uint32) []*CachedTag {
	c.mu.RLock()
	defer c.mu.RUnlock()

	tags := make([]*CachedTag, 0)
	for _, gop := range c.gops {
		for _, tag := range gop.Tags {
			if tag.Timestamp >= startTime {
				tags = append(tags, tag)
			}
		}
	}
	return tags
}

func (c *GOPCache) GetFirstKeyFrameTime() uint32 {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if len(c.gops) == 0 {
		return 0
	}
	return c.gops[0].StartTime
}

func (c *GOPCache) GetLastKeyFrameTime() uint32 {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if len(c.gops) == 0 {
		return 0
	}
	return c.gops[len(c.gops)-1].StartTime
}
