package mcpserver

import (
	"fmt"
	"strings"
)

func requireMutationString(value, field string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", fmt.Errorf("%s is required", field)
	}
	return trimmed, nil
}

func normalizeMutationIDs(ids []string, field string) ([]string, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%s must contain at least one id", field)
	}
	out := make([]string, 0, len(ids))
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, fmt.Errorf("%s[%d] must not be empty", field, i)
		}
		out = append(out, id)
	}
	return out, nil
}

func validateMutationPort(port int, field string) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("%s must be from 1 to 65535", field)
	}
	return nil
}

type tagSetOutput struct {
	Action  string   `json:"action"`
	IDArray []string `json:"id_array"`
	Tag     string   `json:"tag"`
}
