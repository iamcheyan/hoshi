package chat

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/iamcheyan/hoshi/internal/pimsg"
	"math"
	"testing"
)

func TestBedrockCostWithoutTotal(t *testing.T) {
	b := NewBedrock("", "")
	b.client = func(context.Context, *bedrockruntime.ConverseStreamInput) (*bedrockruntime.ConverseStreamEventStream, error) {
		return sdkStream(sdkEvents(nil, sdkText("ok"), &types.ConverseStreamOutputMemberMessageStop{Value: types.MessageStopEvent{StopReason: types.StopReasonEndTurn}}, &types.ConverseStreamOutputMemberMetadata{Value: types.ConverseStreamMetadataEvent{Usage: &types.TokenUsage{InputTokens: aws.Int32(1000), OutputTokens: aws.Int32(100)}}})), nil
	}
	var cost float64
	result := b.Send(context.Background(), Request{Provider: "bedrock", Model: "jp.anthropic.claude-haiku-5-5", Text: "test", OnMessage: func(m pimsg.Message) error {
		if m.Usage != nil {
			cost += m.Usage.Cost.Total
		}
		return nil
	}}, nil)
	if result.Err != nil || result.Usage == nil || result.Usage.TotalTokens != 1100 || math.Abs(cost-0.000165) > 1e-12 {
		t.Fatalf("usage=%+v cost=%g err=%v", result.Usage, cost, result.Err)
	}
}

func TestBedrockPiCost(t *testing.T) {
	for _, provider := range []string{"bedrock", "amazon-bedrock"} {
		m := piAssistantMessage(Request{Provider: provider, Model: "jp.anthropic.claude-haiku-5-5"}, Result{Usage: &Usage{InputTokens: 1000, OutputTokens: 100, CacheReadTokens: 2000, CacheWriteTokens: 1000, CacheWrite1hTokens: 200}})
		c := m.Usage.Cost
		if math.Abs(c.Total-0.000341) > 1e-12 || math.Abs(c.CacheWrite-0.000154) > 1e-12 || c.Input == 0 || c.Output == 0 || c.CacheRead == 0 {
			t.Errorf("%s cost %+v", provider, c)
		}
	}
}
