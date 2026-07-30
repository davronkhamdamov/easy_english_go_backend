package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGrammarAPIEndpoints(t *testing.T) {
	cfg := DefaultConfig()
	router := NewRouter(cfg, nil)
	handler := router.SetupRoutes()

	t.Run("GET /api/v1/grammar/topics", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/grammar/topics", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp map[string]interface{}
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}

		if resp["status"] != "success" {
			t.Errorf("expected status 'success', got %v", resp["status"])
		}

		topics, ok := resp["topics"].([]interface{})
		if !ok || len(topics) == 0 {
			t.Errorf("expected topics array, got %v", resp["topics"])
		}
	})

	t.Run("POST /api/v1/grammar/exercise/submit", func(t *testing.T) {
		payload := GrammarExerciseSubmitRequest{
			TopicID: "topic_articles",
			Answers: map[string]string{
				"ex_articles_1": "The",
			},
			TimeSpentSeconds: 45,
		}
		body, _ := json.Marshal(payload)

		req := httptest.NewRequest("POST", "/api/v1/grammar/exercise/submit", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp GrammarExerciseSubmitResponse
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode submission response: %v", err)
		}

		if resp.Status != "success" {
			t.Errorf("expected status 'success', got %s", resp.Status)
		}
		if resp.ScorePercentage != 100.0 {
			t.Errorf("expected 100.0 score percentage, got %f", resp.ScorePercentage)
		}
	})

	t.Run("POST /api/v1/grammar/mistakes/log", func(t *testing.T) {
		payload := GrammarMistakeLogRequest{
			TopicCategory:    "Subject-Verb Agreement",
			OriginalSentence: "The list of items are on the desk.",
			CorrectedSentence: "The list of items IS on the desk.",
			Explanation:      "The singular head noun 'list' requires singular verb 'is'.",
		}
		body, _ := json.Marshal(payload)

		req := httptest.NewRequest("POST", "/api/v1/grammar/mistakes/log", bytes.NewBuffer(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp map[string]interface{}
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode mistake log response: %v", err)
		}

		if resp["status"] != "success" {
			t.Errorf("expected status 'success', got %v", resp["status"])
		}
	})

	t.Run("GET /api/v1/grammar/mistakes", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/grammar/mistakes", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp map[string]interface{}
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode mistakes response: %v", err)
		}

		if resp["status"] != "success" {
			t.Errorf("expected status 'success', got %v", resp["status"])
		}
	})

	t.Run("GET /api/v1/grammar/recommendations", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/grammar/recommendations", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp WeakTopicRecommendationResponse
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode recommendations response: %v", err)
		}

		if resp.Status != "success" {
			t.Errorf("expected status 'success', got %s", resp.Status)
		}
	})
}
