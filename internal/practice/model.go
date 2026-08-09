package practice

import (
	"context"
	"errors"
	"time"
)

var (
	ErrContentNotFound = errors.New("practice content item not found")
)

// PracticeContent represents an IELTS practice item (speaking prompt, essay prompt, mock paper, grammar drill).
type PracticeContent struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Module         string    `json:"module"`     // speaking, writing, reading, listening, grammar, placement
	Difficulty     string    `json:"difficulty"` // easy, medium, hard, band_7_plus
	QuestionPrompt string    `json:"question_prompt"`
	SampleAnswer   string    `json:"sample_answer,omitempty"`
	AudioURL       string    `json:"audio_url,omitempty"`
	WordCount      int       `json:"word_count,omitempty"`
	DurationMins   int       `json:"duration_mins,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// CreateContentRequest DTO for creating practice content.
type CreateContentRequest struct {
	Title          string `json:"title"`
	Module         string `json:"module"`
	Difficulty     string `json:"difficulty"`
	QuestionPrompt string `json:"question_prompt"`
	SampleAnswer   string `json:"sample_answer,omitempty"`
	AudioURL       string `json:"audio_url,omitempty"`
	WordCount      int    `json:"word_count,omitempty"`
	DurationMins   int    `json:"duration_mins,omitempty"`
}

// Repository handles persistence operations for practice content.
type Repository interface {
	Create(ctx context.Context, item *PracticeContent) error
	GetByID(ctx context.Context, id string) (*PracticeContent, error)
	List(ctx context.Context, module, difficulty, search string) ([]*PracticeContent, error)
	Update(ctx context.Context, item *PracticeContent) error
	Delete(ctx context.Context, id string) error
}

// Service defines business logic for practice content management.
type Service interface {
	CreateContent(ctx context.Context, req CreateContentRequest) (*PracticeContent, error)
	GetContent(ctx context.Context, id string) (*PracticeContent, error)
	ListContent(ctx context.Context, module, difficulty, search string) ([]*PracticeContent, error)
	UpdateContent(ctx context.Context, id string, req CreateContentRequest) (*PracticeContent, error)
	DeleteContent(ctx context.Context, id string) error
}
