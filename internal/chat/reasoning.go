package chat

import "encoding/json"

// Prefer one plain reasoning field, as Pi does for compatible endpoints that
// duplicate the same tokens under several aliases.
func openAIReasoningText(content map[string]json.RawMessage) (text, field string) {
	for _, field := range []string{"reasoning_content", "reasoning", "reasoning_text"} {
		var text string
		if json.Unmarshal(content[field], &text) == nil && text != "" {
			return text, field
		}
	}
	var details []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Summary string `json:"summary"`
	}
	_ = json.Unmarshal(content["reasoning_details"], &details)
	for _, detail := range details {
		switch detail.Type {
		case "reasoning.text":
			text += detail.Text
		case "reasoning.summary":
			text += detail.Summary
		}
	}
	return text, ""
}
