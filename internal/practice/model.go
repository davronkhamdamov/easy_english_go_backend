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

// Placement DTOs
type PlacementSubmitRequest struct {
	SessionID   string         `json:"session_id"`
	TargetBand  float64        `json:"target_band"`
	UserAnswers map[string]int `json:"user_answers"`
}

type DailyScheduleItemResponse struct {
	Day             string `json:"day"`
	FocusSkill      string `json:"focus_skill"`
	DurationMinutes int    `json:"duration_minutes"`
	Action          string `json:"action"`
}

type PlacementSubmitResponse struct {
	OverallBand             float64                     `json:"overall_band"`
	GrammarBand             float64                     `json:"grammar_band"`
	VocabularyBand          float64                     `json:"vocabulary_band"`
	ReadingBand             float64                     `json:"reading_band"`
	ListeningBand           float64                     `json:"listening_band"`
	CEFREquivalent          string                      `json:"cefr_equivalent"`
	TargetBand              float64                     `json:"target_band"`
	RecommendedDailyMinutes int                         `json:"recommended_daily_minutes"`
	EstimatedWeeksToTarget  int                         `json:"estimated_weeks_to_target"`
	SkillBreakdown          map[string]float64          `json:"skill_breakdown"`
	Strengths               []string                    `json:"strengths"`
	Weaknesses              []string                    `json:"weaknesses"`
	WeeklySchedule          []DailyScheduleItemResponse `json:"weekly_schedule"`
	KeyMilestones           []string                    `json:"key_milestones"`
}

// Vocabulary DTOs
type VocabularyReviewRequest struct {
	WordID          string  `json:"word_id"`
	Rating          string  `json:"rating"`
	EasinessFactor  float64 `json:"easiness_factor"`
	RepetitionCount int     `json:"repetition_count"`
	IntervalDays    int     `json:"interval_days"`
	MasteryLevel    int     `json:"mastery_level"`
}

type VocabularyReviewResponse struct {
	Status          string  `json:"status"`
	WordID          string  `json:"word_id"`
	MasteryLevel    int     `json:"mastery_level"`
	EasinessFactor  float64 `json:"easiness_factor"`
	RepetitionCount int     `json:"repetition_count"`
	IntervalDays    int     `json:"interval_days"`
	NextReviewAt    string  `json:"next_review_at"`
	Message         string  `json:"message"`
}

// Grammar DTOs
type GrammarRuleDTO struct {
	ID                  string   `json:"id"`
	TopicID             string   `json:"topic_id"`
	Title               string   `json:"title"`
	Summary             string   `json:"summary"`
	DetailedExplanation string   `json:"detailed_explanation"`
	Examples            []string `json:"examples"`
	CommonPitfalls      []string `json:"common_pitfalls"`
}

type GrammarExerciseDTO struct {
	ID                string   `json:"id"`
	TopicID           string   `json:"topic_id"`
	RuleID            string   `json:"rule_id"`
	Type              string   `json:"type"`
	Prompt            string   `json:"prompt"`
	SentenceWithBlank string   `json:"sentence_with_blank,omitempty"`
	Options           []string `json:"options"`
	CorrectAnswer     string   `json:"correct_answer"`
	Explanation       string   `json:"explanation"`
	Difficulty        string   `json:"difficulty"`
}

type GrammarTopicDTO struct {
	ID                string               `json:"id"`
	Title             string               `json:"title"`
	Description       string               `json:"description"`
	CEFRLevel         string               `json:"cefr_level"`
	Status            string               `json:"status"`
	MasteryPercentage float64              `json:"mastery_percentage"`
	OrderIndex        int                  `json:"order_index"`
	PrerequisiteIDs   []string             `json:"prerequisite_ids"`
	IconName          string               `json:"icon_name"`
	Rules             []GrammarRuleDTO     `json:"rules"`
	Exercises         []GrammarExerciseDTO `json:"exercises"`
}

type GrammarExerciseSubmitRequest struct {
	TopicID          string            `json:"topic_id"`
	Answers          map[string]string `json:"answers"`
	TimeSpentSeconds int               `json:"time_spent_seconds"`
}

type GrammarExerciseSubmitResponse struct {
	Status               string   `json:"status"`
	TopicID              string   `json:"topic_id"`
	ScorePercentage      float64  `json:"score_percentage"`
	CorrectCount         int      `json:"correct_count"`
	TotalQuestions       int      `json:"total_questions"`
	NewMasteryPercentage float64  `json:"new_mastery_percentage"`
	NewTopicStatus       string   `json:"new_topic_status"`
	MistakesLogged       int      `json:"mistakes_logged"`
	LoggedMistakeIDs     []string `json:"logged_mistake_ids"`
	Message              string   `json:"message"`
}

type GrammarMistakeDTO struct {
	ID                string    `json:"id"`
	TopicCategory     string    `json:"topic_category"`
	OriginalSentence  string    `json:"original_sentence"`
	CorrectedSentence string    `json:"corrected_sentence"`
	Explanation       string    `json:"explanation"`
	OccurrenceCount   int       `json:"occurrence_count"`
	FirstSeenAt       time.Time `json:"first_seen_at"`
	LastSeenAt        time.Time `json:"last_seen_at"`
	IsResolved        bool      `json:"is_resolved"`
}

type GrammarMistakeLogRequest struct {
	TopicCategory     string `json:"topic_category"`
	OriginalSentence  string `json:"original_sentence"`
	CorrectedSentence string `json:"corrected_sentence"`
	Explanation       string `json:"explanation"`
}

type WeakTopicRecommendationResponse struct {
	Status               string            `json:"status"`
	WeakTopics           []GrammarTopicDTO `json:"weak_topics"`
	PrimaryFocusTopic    string            `json:"primary_focus_topic"`
	RecommendationReason string            `json:"recommendation_reason"`
	TotalMistakesTracked int               `json:"total_mistakes_tracked"`
}

// Mock Exam DTOs
type MockExamSubmissionRequest struct {
	ExamPaperID      string            `json:"exam_paper_id"`
	ExamType         string            `json:"exam_type"`
	TimeTakenSeconds int               `json:"time_taken_seconds"`
	UserAnswers      map[string]string `json:"user_answers"`
}

type MockExamResultDTO struct {
	ID                      string            `json:"id"`
	UserID                  string            `json:"user_id"`
	ExamPaperID             string            `json:"exam_paper_id"`
	ExamTitle               string            `json:"exam_title"`
	ExamType                string            `json:"exam_type"`
	OverallBand             float64           `json:"overall_band"`
	ReadingBand             float64           `json:"reading_band"`
	ListeningBand           float64           `json:"listening_band"`
	WritingBand             float64           `json:"writing_band"`
	SpeakingBand            float64           `json:"speaking_band"`
	ReadingRawScore         int               `json:"reading_raw_score"`
	ListeningRawScore        int               `json:"listening_raw_score"`
	TotalReadingQuestions   int               `json:"total_reading_questions"`
	TotalListeningQuestions  int               `json:"total_listening_questions"`
	TimeTakenSeconds        int               `json:"time_taken_seconds"`
	UserAnswers             map[string]string `json:"user_answers"`
	CreatedAt               string            `json:"created_at"`
}

// Repository handles persistence operations for practice content.
type Repository interface {
	Create(ctx context.Context, item *PracticeContent) error
	GetByID(ctx context.Context, id string) (*PracticeContent, error)
	List(ctx context.Context, module, difficulty, search string) ([]*PracticeContent, error)
	Update(ctx context.Context, item *PracticeContent) error
	Delete(ctx context.Context, id string) error
	GetGrammarTopics(ctx context.Context) ([]GrammarTopicDTO, error)
	AddGrammarTopic(ctx context.Context, topic GrammarTopicDTO) error
	GetGrammarMistakes(ctx context.Context) ([]GrammarMistakeDTO, error)
	AddGrammarMistake(ctx context.Context, m GrammarMistakeDTO) error
	GetMockExamHistory(ctx context.Context) ([]MockExamResultDTO, error)
	AddMockExamResult(ctx context.Context, res MockExamResultDTO) error
}

// Service defines business logic for practice content management.
type Service interface {
	CreateContent(ctx context.Context, req CreateContentRequest) (*PracticeContent, error)
	GetContent(ctx context.Context, id string) (*PracticeContent, error)
	ListContent(ctx context.Context, module, difficulty, search string) ([]*PracticeContent, error)
	UpdateContent(ctx context.Context, id string, req CreateContentRequest) (*PracticeContent, error)
	DeleteContent(ctx context.Context, id string) error
	SubmitPlacement(ctx context.Context, req PlacementSubmitRequest) (*PlacementSubmitResponse, error)
	ReviewVocabulary(ctx context.Context, req VocabularyReviewRequest) (*VocabularyReviewResponse, error)
	GetGrammarTopics(ctx context.Context) ([]GrammarTopicDTO, error)
	AddGrammarTopic(ctx context.Context, topic GrammarTopicDTO) error
	SubmitGrammarExercise(ctx context.Context, req GrammarExerciseSubmitRequest) (*GrammarExerciseSubmitResponse, error)
	LogGrammarMistake(ctx context.Context, req GrammarMistakeLogRequest) (*GrammarMistakeDTO, error)
	GetGrammarMistakes(ctx context.Context) ([]GrammarMistakeDTO, error)
	GetWeakTopicRecommendations(ctx context.Context) (*WeakTopicRecommendationResponse, error)
	GetFiveTierRecommendations(ctx context.Context) (map[string]any, error)
	GetMockExamPapers(ctx context.Context, examType string) ([]map[string]any, error)
	SubmitMockExam(ctx context.Context, req MockExamSubmissionRequest) (*MockExamResultDTO, error)
	GetMockExamHistory(ctx context.Context) ([]MockExamResultDTO, error)
}
