package mcpserver

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/wueestry/adaptix-mcp/internal/config"
)

const (
	// defaultTextLimit bounds free-form per-item text such as task output or
	// notes before the whole response cap is applied.
	defaultTextLimit = 2048

	// listEnvelopeOverhead reserves space for the JSON around a list (keys,
	// count, truncation note) when trimming items to the output budget.
	listEnvelopeOverhead = 256

	// maskedValue replaces secret-bearing credential values by default.
	maskedValue = "[redacted]"
)

// formatter holds output limits and provides key-tolerant summary helpers,
// per-text truncation, list trimming, and the global output cap.
type formatter struct {
	maxOutput int
	textLimit int
}

func newFormatter(cfg config.Config) *formatter {
	maxOut := cfg.MaxOutput
	if maxOut <= 0 {
		maxOut = config.DefaultMaxOutput
	}
	textLimit := defaultTextLimit
	if maxOut < textLimit {
		textLimit = maxOut
	}
	return &formatter{maxOutput: maxOut, textLimit: textLimit}
}

// truncationMarker is the visible suffix appended whenever text or items are
// removed to respect an output limit.
func truncationMarker(removed int) string {
	return fmt.Sprintf("… [truncated %d bytes]", removed)
}

// text applies the per-field text limit.
func (f *formatter) text(s string) string {
	return capString(s, f.textLimit)
}

// capString truncates s so that the result, including the visible marker, is
// at most max bytes. If max is too small to hold even a marker, it hard-cuts
// at a UTF-8 boundary instead.
func capString(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	marker := truncationMarker(len(s))
	budget := max - len(marker)
	if budget < 0 {
		return trimUTF8(s, max)
	}
	prefix := trimUTF8(s, budget)
	removed := len(s) - len(prefix)
	return prefix + truncationMarker(removed)
}

func trimUTF8(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// ListMeta is embedded in list outputs and carries counts, pagination and
// truncation information when items were omitted by limit or MaxOutput.
type ListMeta struct {
	Count      int    `json:"count" jsonschema:"number of items included in this response"`
	Total      int    `json:"total" jsonschema:"total number of matching items in the fetched list before offset, limit and output-size trimming"`
	NextOffset int    `json:"next_offset,omitempty" jsonschema:"offset to pass to the next call to continue listing; omitted when nothing remains"`
	Truncated  bool   `json:"truncated,omitempty" jsonschema:"true when items were omitted by limit or output-size trimming"`
	Note       string `json:"note,omitempty" jsonschema:"visible truncation marker, omitted item count and next offset when available"`
}

// fitList keeps up to limit items (0 means no explicit item cap) as long as
// they fit within maxOutput, reserving room for the surrounding JSON and a
// truncation note. items is the candidate slice starting at logical offset
// baseOffset; total is the number of matching items before offset/limit/size
// trimming. The returned slice is always non-nil so it marshals as [].
func (f *formatter) fitList[T any](items []T, total, limit, baseOffset int) ([]T, ListMeta) {
	if total < 0 {
		total = 0
	}
	budget := f.maxOutput - listEnvelopeOverhead
	if budget < 0 {
		budget = 0
	}

	maxKeep := len(items)
	if limit > 0 && maxKeep > limit {
		maxKeep = limit
	}

	used := 0
	keep := 0
	for keep < maxKeep {
		cost := jsonSize(items[keep])
		if keep > 0 {
			cost++ // separating comma inside the JSON array
		}
		if used+cost > budget {
			break
		}
		used += cost
		keep++
	}

	kept := make([]T, 0, keep)
	kept = append(kept, items[:keep]...)

	meta := ListMeta{Count: keep, Total: total}
	if keep < len(items) {
		droppedBytes := 0
		for i := keep; i < len(items); i++ {
			droppedBytes += jsonSize(items[i])
			if i > keep {
				droppedBytes++
			}
		}
		meta.Truncated = true
		meta.NextOffset = baseOffset + keep
		meta.Note = fmt.Sprintf("%s (%d more items omitted; next offset: %d)",
			truncationMarker(droppedBytes), len(items)-keep, meta.NextOffset)
	}
	return kept, meta
}

// fitPaged applies a client-side offset and limit to a full list and trims
// the page to the output size budget.
func (f *formatter) fitPaged[T any](items []T, limit, offset int) ([]T, ListMeta) {
	total := len(items)
	if offset < 0 {
		offset = 0
	}
	page := items
	if offset >= total {
		page = items[:0]
	} else if offset > 0 {
		page = items[offset:]
	}
	return f.fitList(page, total, limit, offset)
}

func jsonSize(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len(b)
}

// result renders the structured output as compact, concise JSON text and
// enforces the global MaxOutput cap with a visible truncation marker.
func (f *formatter) result(out any) *mcp.CallToolResult {
	b, err := json.Marshal(out)
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("encode tool result: %v", err)}},
			IsError: true,
		}
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: capString(string(b), f.maxOutput)}},
	}
}

// clampLimit applies default and maximum bounds to a user-supplied limit.
func clampLimit(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

// isSecretKey reports whether a credential field name looks secret-bearing.
func isSecretKey(key string) bool {
	k := strings.ToLower(key)
	for _, needle := range []string{"pass", "secret", "hash", "token"} {
		if strings.Contains(k, needle) {
			return true
		}
	}
	return false
}

// maskSecrets returns a copy of m where secret-bearing keys are replaced by
// maskedValue unless includeSecrets is true. Empty values stay empty.
func maskSecrets(m map[string]any, includeSecrets bool) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if !includeSecrets && isSecretKey(k) {
			switch val := v.(type) {
			case nil:
				out[k] = nil
			case string:
				if val == "" {
					out[k] = ""
				} else {
					out[k] = maskedValue
				}
			default:
				out[k] = maskedValue
			}
			continue
		}
		out[k] = v
	}
	return out
}

// mapString extracts the first present, non-empty value for any candidate
// key, tolerating missing fields and string/number variations between Adaptix
// versions.
func mapString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch val := v.(type) {
		case string:
			if val != "" {
				return val
			}
		case float64:
			return strconv.FormatFloat(val, 'f', -1, 64)
		case json.Number:
			return val.String()
		case bool:
			return strconv.FormatBool(val)
		}
	}
	return ""
}

func mapInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch val := v.(type) {
		case float64:
			return int64(val)
		case int:
			return int64(val)
		case int64:
			return val
		case json.Number:
			if i, err := val.Int64(); err == nil {
				return i
			}
		case string:
			if i, err := strconv.ParseInt(val, 10, 64); err == nil {
				return i
			}
		}
	}
	return 0
}

func mapInt(m map[string]any, keys ...string) int {
	return int(mapInt64(m, keys...))
}

func mapBool(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch val := v.(type) {
		case bool:
			return val
		case string:
			if b, err := strconv.ParseBool(val); err == nil {
				return b
			}
		case float64:
			return val != 0
		}
	}
	return false
}

func mapStrings(m map[string]any, keys ...string) []string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch val := v.(type) {
		case []any:
			out := make([]string, 0, len(val))
			for _, item := range val {
				if s, ok := item.(string); ok && s != "" {
					out = append(out, s)
				}
			}
			return out
		case []string:
			return append([]string(nil), val...)
		case string:
			if val != "" {
				return []string{val}
			}
		}
	}
	return nil
}
