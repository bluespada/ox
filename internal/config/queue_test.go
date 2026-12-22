package config

import (
	"errors"
	"testing"
)

func TestShouldRejectUnknownQueueModeWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"queue":{"steeringMode":"burst"}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldRejectNegativeQueueLimitWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"queue":{"maxItems":-1}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldAcceptBothQueueModesWhenDecodingSettings(t *testing.T) {
	s, err := DecodeSettings([]byte(`{"queue":{"steeringMode":"all","followUpMode":"one-at-a-time","maxItems":8,"maxItemBytes":1024,"maxBytes":4096}}`))
	if err != nil {
		t.Fatalf("DecodeSettings error = %v", err)
	}
	q := s.Queue
	if q == nil || q.SteeringMode != QueueAll || q.FollowUpMode != QueueOneAtATime || q.MaxItems != 8 || q.MaxItemBytes != 1024 || q.MaxBytes != 4096 {
		t.Fatalf("Queue = %+v, want all/one-at-a-time/8/1024/4096", q)
	}
}
