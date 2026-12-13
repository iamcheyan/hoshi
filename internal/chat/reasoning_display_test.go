package chat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iamcheyan/hoshi/internal/pimsg"
)

func TestOpenAIReasoningBlocks(t *testing.T) {
	for _, field := range []string{"reasoning_content", "reasoning", "reasoning_text"} {
		t.Run(field, func(t *testing.T) {
			var response reply
			var stop string
			raw := fmt.Sprintf(`{"choices":[{"delta":{"%s":"Thought.","content":"Answer."},"finish_reason":"stop"}]}`, field)
			if err := readOpenAIEvent([]byte(raw), true, &response, &stop, nil); err != nil {
				t.Fatal(err)
			}
			result := response.result(context.Background(), stop, nil)
			if result.Text != "Answer." || len(result.AssistantBlocks) != 2 || result.AssistantBlocks[0].Type != pimsg.BlockThinking || result.AssistantBlocks[0].Thinking != "Thought." || result.AssistantBlocks[1].Text != "Answer." {
				t.Fatalf("reasoning and answer blocks lost or reordered: %+v", result)
			}
		})
	}
}

func TestTaggedThinkingSeparatedFromAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{"<th", "ink>Thought.", "</th", "ink>", "Answer."} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", chunk)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	var visible strings.Builder
	result := NewOpenAI(server.URL+completionPath, true).Send(context.Background(), Request{Model: "test", Text: "hi", Thinking: ThinkingAuto}, func(s string) { visible.WriteString(s) })
	if result.Err != nil || result.Text != "Answer." || visible.String() != "Answer." || len(result.AssistantBlocks) != 2 || result.AssistantBlocks[0].Thinking != "Thought." {
		t.Fatalf("tagged thinking leaked into answer or was lost: %+v, visible=%q", result, visible.String())
	}
}
