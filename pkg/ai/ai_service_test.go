package ai

import (
	"context"
	"testing"
	"time"
)

func TestEvaluateWritingMockFallback(t *testing.T) {
	svc := NewAIService(Config{
		OpenAIAPIKey: "", // triggers mock fallback
		HTTPTimeout:  5 * time.Second,
	})

	ctx := context.Background()
	eval, err := svc.EvaluateWriting(ctx, "Sample IELTS essay about technology...", "Task 2", "Discuss advantages and disadvantages of technology.")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if eval.OverallBand < 1.0 || eval.OverallBand > 9.0 {
		t.Errorf("expected overall band between 1.0 and 9.0, got %f", eval.OverallBand)
	}

	if len(eval.Strengths) == 0 {
		t.Errorf("expected non-empty strengths feedback")
	}
}

func TestExplainVocabulary(t *testing.T) {
	svc := NewAIService(Config{
		GeminiAPIKey: "",
	})

	ctx := context.Background()
	expl, err := svc.ExplainVocabulary(ctx, "foster", "The school aims to foster innovation.")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if expl.Word != "foster" {
		t.Errorf("expected word 'foster', got '%s'", expl.Word)
	}

	if expl.CEFRLevel != "C1" {
		t.Errorf("expected CEFR level C1, got '%s'", expl.CEFRLevel)
	}
}
