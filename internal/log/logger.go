package log

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Logger struct {
	mu   sync.Mutex
	file *os.File
	path string
}

type logEntry struct {
	Timestamp string `json:"ts"`
	EventType string `json:"event_type"`
	Data      any    `json:"data"`
}

func NewSessionLogger(dir string) (*Logger, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir: %w", err)
	}

	filename := fmt.Sprintf("ee-%s.jsonl", time.Now().Format("20060102-150405"))
	path := filepath.Join(dir, filename)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}

	slog.Info("session logger started", "path", path)
	return &Logger{file: f, path: path}, nil
}

func (l *Logger) LogEvent(eventType string, data any) {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry := logEntry{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		EventType: eventType,
		Data:      data,
	}

	b, err := json.Marshal(entry)
	if err != nil {
		slog.Error("marshal log entry", "err", err)
		return
	}

	b = append(b, '\n')
	if _, err := l.file.Write(b); err != nil {
		slog.Error("write log entry", "err", err)
	}
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		return l.file.Close()
	}
	return nil
}

func (l *Logger) Path() string {
	return l.path
}
