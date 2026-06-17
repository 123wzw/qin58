-- 直播房间表
CREATE TABLE IF NOT EXISTS rooms (
    id BIGSERIAL PRIMARY KEY,
    room_id VARCHAR(64) UNIQUE NOT NULL,
    title VARCHAR(255) NOT NULL,
    description TEXT,
    owner_id VARCHAR(64) NOT NULL,
    owner_name VARCHAR(128),
    status VARCHAR(32) NOT NULL DEFAULT 'idle', -- idle, live, ended
    cover_url VARCHAR(512),
    max_viewers INTEGER DEFAULT 0,
    is_recorded BOOLEAN DEFAULT TRUE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    started_at TIMESTAMP WITH TIME ZONE,
    ended_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_rooms_owner_id ON rooms(owner_id);
CREATE INDEX idx_rooms_status ON rooms(status);
CREATE INDEX idx_rooms_created_at ON rooms(created_at);

-- 直播流会话表
CREATE TABLE IF NOT EXISTS stream_sessions (
    id BIGSERIAL PRIMARY KEY,
    room_id VARCHAR(64) NOT NULL REFERENCES rooms(room_id) ON DELETE CASCADE,
    session_id VARCHAR(64) UNIQUE NOT NULL,
    stream_key VARCHAR(128) UNIQUE NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'waiting', -- waiting, active, ended
    resolution VARCHAR(32),
    video_codec VARCHAR(32),
    audio_codec VARCHAR(32),
    bitrate BIGINT,
    fps INTEGER,
    duration INTEGER DEFAULT 0, -- seconds
    viewer_count INTEGER DEFAULT 0,
    peak_viewers INTEGER DEFAULT 0,
    sdp_offer TEXT,
    sdp_answer TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    started_at TIMESTAMP WITH TIME ZONE,
    ended_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_stream_sessions_room_id ON stream_sessions(room_id);
CREATE INDEX idx_stream_sessions_status ON stream_sessions(status);
CREATE INDEX idx_stream_sessions_started_at ON stream_sessions(started_at);

-- 观看记录表
CREATE TABLE IF NOT EXISTS view_sessions (
    id BIGSERIAL PRIMARY KEY,
    room_id VARCHAR(64) NOT NULL REFERENCES rooms(room_id) ON DELETE CASCADE,
    session_id VARCHAR(64) NOT NULL REFERENCES stream_sessions(session_id) ON DELETE CASCADE,
    viewer_id VARCHAR(64) NOT NULL,
    viewer_name VARCHAR(128),
    viewer_ip VARCHAR(64),
    protocol VARCHAR(16), -- hls, dash, flv
    initial_quality VARCHAR(32),
    current_quality VARCHAR(32),
    watch_duration INTEGER DEFAULT 0, -- seconds
    user_agent TEXT,
    joined_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    left_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_view_sessions_room_id ON view_sessions(room_id);
CREATE INDEX idx_view_sessions_session_id ON view_sessions(session_id);
CREATE INDEX idx_view_sessions_viewer_id ON view_sessions(viewer_id);
CREATE INDEX idx_view_sessions_joined_at ON view_sessions(joined_at);

-- 录制文件表
CREATE TABLE IF NOT EXISTS recordings (
    id BIGSERIAL PRIMARY KEY,
    room_id VARCHAR(64) NOT NULL REFERENCES rooms(room_id) ON DELETE CASCADE,
    session_id VARCHAR(64) NOT NULL REFERENCES stream_sessions(session_id) ON DELETE CASCADE,
    recording_id VARCHAR(64) UNIQUE NOT NULL,
    title VARCHAR(255),
    file_path VARCHAR(512),
    file_name VARCHAR(255),
    file_size BIGINT DEFAULT 0,
    duration INTEGER DEFAULT 0, -- seconds
    resolution VARCHAR(32),
    format VARCHAR(16) DEFAULT 'mp4',
    storage_type VARCHAR(32) DEFAULT 'minio', -- local, minio
    object_key VARCHAR(256),
    bucket_name VARCHAR(128),
    download_url VARCHAR(512),
    preview_url VARCHAR(512),
    status VARCHAR(32) DEFAULT 'recording', -- recording, processing, ready, failed
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_recordings_room_id ON recordings(room_id);
CREATE INDEX idx_recordings_session_id ON recordings(session_id);
CREATE INDEX idx_recordings_status ON recordings(status);
CREATE INDEX idx_recordings_created_at ON recordings(created_at);

-- 观看统计（按天聚合）
CREATE TABLE IF NOT EXISTS daily_stats (
    id BIGSERIAL PRIMARY KEY,
    room_id VARCHAR(64) NOT NULL REFERENCES rooms(room_id) ON DELETE CASCADE,
    date DATE NOT NULL,
    total_viewers INTEGER DEFAULT 0,
    total_view_duration BIGINT DEFAULT 0, -- seconds
    peak_viewers INTEGER DEFAULT 0,
    live_count INTEGER DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(room_id, date)
);

CREATE INDEX idx_daily_stats_room_id ON daily_stats(room_id);
CREATE INDEX idx_daily_stats_date ON daily_stats(date);

-- 码率切换日志
CREATE TABLE IF NOT EXISTS quality_switch_logs (
    id BIGSERIAL PRIMARY KEY,
    view_session_id BIGINT REFERENCES view_sessions(id) ON DELETE SET NULL,
    viewer_id VARCHAR(64) NOT NULL,
    room_id VARCHAR(64) NOT NULL,
    from_quality VARCHAR(32),
    to_quality VARCHAR(32),
    reason VARCHAR(64),
    bandwidth_bps BIGINT,
    buffer_level FLOAT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_quality_switch_logs_room_id ON quality_switch_logs(room_id);
CREATE INDEX idx_quality_switch_logs_viewer_id ON quality_switch_logs(viewer_id);
CREATE INDEX idx_quality_switch_logs_created_at ON quality_switch_logs(created_at);

-- 创建更新时间触发器函数
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- 为各个表添加更新时间触发器
CREATE TRIGGER update_rooms_updated_at BEFORE UPDATE ON rooms
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER update_stream_sessions_updated_at BEFORE UPDATE ON stream_sessions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER update_recordings_updated_at BEFORE UPDATE ON recordings
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TRIGGER update_daily_stats_updated_at BEFORE UPDATE ON daily_stats
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- AI任务队列表
CREATE TABLE IF NOT EXISTS ai_tasks (
    id BIGSERIAL PRIMARY KEY,
    task_id VARCHAR(64) UNIQUE NOT NULL,
    recording_id VARCHAR(64) NOT NULL REFERENCES recordings(recording_id) ON DELETE CASCADE,
    task_type VARCHAR(32) NOT NULL, -- chapter_detection, transcription, summarization
    status VARCHAR(32) NOT NULL DEFAULT 'pending', -- pending, processing, completed, failed
    progress INTEGER DEFAULT 0, -- 0-100
    progress_message TEXT,
    error_message TEXT,
    result JSONB,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    started_at TIMESTAMP WITH TIME ZONE,
    completed_at TIMESTAMP WITH TIME ZONE
);

CREATE INDEX idx_ai_tasks_recording_id ON ai_tasks(recording_id);
CREATE INDEX idx_ai_tasks_status ON ai_tasks(status);
CREATE INDEX idx_ai_tasks_task_type ON ai_tasks(task_type);
CREATE INDEX idx_ai_tasks_created_at ON ai_tasks(created_at);

CREATE TRIGGER update_ai_tasks_updated_at BEFORE UPDATE ON ai_tasks
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- 章节表
CREATE TABLE IF NOT EXISTS chapters (
    id BIGSERIAL PRIMARY KEY,
    recording_id VARCHAR(64) NOT NULL REFERENCES recordings(recording_id) ON DELETE CASCADE,
    chapter_id VARCHAR(64) UNIQUE NOT NULL,
    title VARCHAR(255) NOT NULL,
    description TEXT,
    start_time INTEGER NOT NULL, -- seconds from start
    end_time INTEGER, -- seconds from start
    thumbnail_url VARCHAR(512),
    slide_image_url VARCHAR(512), -- PPT切换帧截图
    frame_score FLOAT, -- 画面突变检测分数
    position INTEGER NOT NULL, -- 章节顺序
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_chapters_recording_id ON chapters(recording_id);
CREATE INDEX idx_chapters_start_time ON chapters(start_time);
CREATE INDEX idx_chapters_position ON chapters(position);

CREATE TRIGGER update_chapters_updated_at BEFORE UPDATE ON chapters
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- 字幕表
CREATE TABLE IF NOT EXISTS subtitles (
    id BIGSERIAL PRIMARY KEY,
    recording_id VARCHAR(64) NOT NULL REFERENCES recordings(recording_id) ON DELETE CASCADE,
    subtitle_id VARCHAR(64) UNIQUE NOT NULL,
    language VARCHAR(16) DEFAULT 'zh',
    start_time INTEGER NOT NULL, -- milliseconds from start
    end_time INTEGER NOT NULL, -- milliseconds from start
    text TEXT NOT NULL,
    confidence FLOAT DEFAULT 1.0, -- Whisper识别置信度
    speaker VARCHAR(64), -- 说话人标识
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_subtitles_recording_id ON subtitles(recording_id);
CREATE INDEX idx_subtitles_start_time ON subtitles(start_time);
CREATE INDEX idx_subtitles_text ON subtitles USING GIN (to_tsvector('chinese', text));
CREATE INDEX idx_subtitles_language ON subtitles(language);

CREATE TRIGGER update_subtitles_updated_at BEFORE UPDATE ON subtitles
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- 摘要表
CREATE TABLE IF NOT EXISTS summaries (
    id BIGSERIAL PRIMARY KEY,
    recording_id VARCHAR(64) NOT NULL REFERENCES recordings(recording_id) ON DELETE CASCADE,
    summary_id VARCHAR(64) UNIQUE NOT NULL,
    summary_type VARCHAR(32) NOT NULL, -- full, brief, key_points
    content TEXT NOT NULL, -- 摘要内容
    key_points JSONB, -- 关键知识点数组 [{title, description, start_time, end_time}]
    model VARCHAR(64), -- 使用的LLM模型
    tokens_used INTEGER, -- token消耗
    language VARCHAR(16) DEFAULT 'zh',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_summaries_recording_id ON summaries(recording_id);
CREATE INDEX idx_summaries_summary_type ON summaries(summary_type);

CREATE TRIGGER update_summaries_updated_at BEFORE UPDATE ON summaries
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
