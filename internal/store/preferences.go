package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

var ErrPreferenceValueNotObject = errors.New("preference value must be a valid JSON object")

type Preference struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func (s *Store) GetPreference(ctx context.Context, key string) (Preference, error) {
	if s == nil || s.db == nil {
		return Preference{}, errors.New("database is not open")
	}
	if strings.TrimSpace(key) == "" {
		return Preference{}, errors.New("preference key is required")
	}
	var preference Preference
	var value, updatedAt string
	err := s.db.QueryRowContext(ctx, `
		SELECT key, value_json, updated_at
		FROM preferences WHERE key = ?`, key).Scan(&preference.Key, &value, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Preference{}, sql.ErrNoRows
		}
		return Preference{}, fmt.Errorf("get preference %q: %w", key, err)
	}
	preference.Value, err = canonicalJSONObject(json.RawMessage(value))
	if err != nil {
		return Preference{}, fmt.Errorf("decode preference %q value: %w", key, err)
	}
	preference.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return Preference{}, fmt.Errorf("parse preference %q updated_at: %w", key, err)
	}
	return preference, nil
}

func (s *Store) UpsertPreference(ctx context.Context, key string, value json.RawMessage) (Preference, error) {
	if s == nil || s.db == nil {
		return Preference{}, errors.New("database is not open")
	}
	if strings.TrimSpace(key) == "" {
		return Preference{}, errors.New("preference key is required")
	}
	canonical, err := canonicalJSONObject(value)
	if err != nil {
		return Preference{}, err
	}
	preference := Preference{Key: key, Value: canonical, UpdatedAt: time.Now().UTC()}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO preferences (key, value_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value_json = excluded.value_json,
			updated_at = excluded.updated_at`,
		preference.Key, string(preference.Value), formatTime(preference.UpdatedAt),
	)
	if err != nil {
		return Preference{}, fmt.Errorf("upsert preference %q: %w", key, err)
	}
	return preference, nil
}

func canonicalJSONObject(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, ErrPreferenceValueNotObject
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPreferenceValueNotObject, err)
	}
	if _, ok := decoded.(map[string]any); !ok {
		return nil, ErrPreferenceValueNotObject
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("%w: multiple JSON values", ErrPreferenceValueNotObject)
		}
		return nil, fmt.Errorf("%w: %v", ErrPreferenceValueNotObject, err)
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return nil, fmt.Errorf("canonicalize preference value: %w", err)
	}
	return canonical, nil
}
