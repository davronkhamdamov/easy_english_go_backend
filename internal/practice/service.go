package practice

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type PracticeService struct {
	repo Repository
}

func NewPracticeService(repo Repository) *PracticeService {
	return &PracticeService{repo: repo}
}

func (s *PracticeService) CreateContent(ctx context.Context, req CreateContentRequest) (*PracticeContent, error) {
	req.Title = strings.TrimSpace(req.Title)
	req.QuestionPrompt = strings.TrimSpace(req.QuestionPrompt)

	if req.Title == "" || req.QuestionPrompt == "" {
		return nil, errors.New("title and question_prompt are required")
	}

	module := strings.ToLower(strings.TrimSpace(req.Module))
	if module == "" {
		module = "speaking"
	}
	difficulty := strings.ToLower(strings.TrimSpace(req.Difficulty))
	if difficulty == "" {
		difficulty = "band_7_plus"
	}

	now := time.Now().UTC()
	newItem := &PracticeContent{
		ID:             fmt.Sprintf("prc_%s_%d", module[:3], time.Now().UnixNano()%10000),
		Title:          req.Title,
		Module:         module,
		Difficulty:     difficulty,
		QuestionPrompt: req.QuestionPrompt,
		SampleAnswer:   req.SampleAnswer,
		AudioURL:       req.AudioURL,
		WordCount:      req.WordCount,
		DurationMins:   req.DurationMins,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if err := s.repo.Create(ctx, newItem); err != nil {
		return nil, err
	}

	return newItem, nil
}

func (s *PracticeService) GetContent(ctx context.Context, id string) (*PracticeContent, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *PracticeService) ListContent(ctx context.Context, module, difficulty, search string) ([]*PracticeContent, error) {
	return s.repo.List(ctx, module, difficulty, search)
}

func (s *PracticeService) UpdateContent(ctx context.Context, id string, req CreateContentRequest) (*PracticeContent, error) {
	item, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if req.Title != "" {
		item.Title = req.Title
	}
	if req.QuestionPrompt != "" {
		item.QuestionPrompt = req.QuestionPrompt
	}
	if req.Module != "" {
		item.Module = req.Module
	}
	if req.Difficulty != "" {
		item.Difficulty = req.Difficulty
	}
	if req.SampleAnswer != "" {
		item.SampleAnswer = req.SampleAnswer
	}
	if req.AudioURL != "" {
		item.AudioURL = req.AudioURL
	}
	if req.WordCount > 0 {
		item.WordCount = req.WordCount
	}
	if req.DurationMins > 0 {
		item.DurationMins = req.DurationMins
	}

	if err := s.repo.Update(ctx, item); err != nil {
		return nil, err
	}

	return item, nil
}

func (s *PracticeService) DeleteContent(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}
