package http

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
)

// EncodeCursors encodes a per-channel cursor map into the round-trippable
// query value used by the stream.
func EncodeCursors(cursors map[string]models.Cursor) string {
	if len(cursors) == 0 {
		return ""
	}
	raw, err := json.Marshal(cursors)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeCursors decodes a ?cursors= value. An empty value means no cursors.
func DecodeCursors(raw string) (map[string]models.Cursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid cursors: %w", err)
	}
	var cursors map[string]models.Cursor
	if err := json.Unmarshal(decoded, &cursors); err != nil {
		return nil, fmt.Errorf("invalid cursors: %w", err)
	}
	return cursors, nil
}

// CursorFor returns a pointer to the cursor named for a wire channel.
func CursorFor(cursors map[string]models.Cursor, name string) *models.Cursor {
	if len(cursors) == 0 {
		return nil
	}
	c, ok := cursors[name]
	if !ok || c.StreamID == "" {
		return nil
	}
	return &c
}
