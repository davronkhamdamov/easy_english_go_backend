package practice

import (
	"context"
	"strings"
	"sync"
	"time"
)

// MemoryRepository implements Repository interface in memory.
type MemoryRepository struct {
	mu    sync.RWMutex
	items map[string]*PracticeContent
}

func NewMemoryRepository() *MemoryRepository {
	repo := &MemoryRepository{
		items: make(map[string]*PracticeContent),
	}
	repo.seedInitialData()
	return repo
}

func (m *MemoryRepository) seedInitialData() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	seeds := []*PracticeContent{
		{
			ID:             "prc_spk_001",
			Title:          "Speaking Part 2: Describe a memorable journey",
			Module:         "speaking",
			Difficulty:     "band_7_plus",
			QuestionPrompt: "Describe a memorable journey you took by car or train. You should say where you went, who was with you, and explain why it was memorable.",
			SampleAnswer:   "I would like to talk about an unforgettable road trip across the scenic mountain passes...",
			AudioURL:       "https://example.com/audio/speaking_journey_cuecard.mp3",
			DurationMins:   2,
			CreatedAt:      now.Add(-30 * 24 * time.Hour),
			UpdatedAt:      now,
		},
		{
			ID:             "prc_wrt_002",
			Title:          "Task 2 Essay: Artificial Intelligence in Education",
			Module:         "writing",
			Difficulty:     "band_7_plus",
			QuestionPrompt: "Some people believe that AI tutor engines will replace human teachers in schools. To what extent do you agree or disagree?",
			SampleAnswer:   "While automated grading systems provide immediate feedback, human educators provide emotional support and tailored mentorship...",
			WordCount:      340,
			DurationMins:   40,
			CreatedAt:      now.Add(-25 * 24 * time.Hour),
			UpdatedAt:      now,
		},
		{
			ID:             "prc_rdg_003",
			Title:          "Academic Reading Mock Paper: Renewable Energy Innovations",
			Module:         "reading",
			Difficulty:     "medium",
			QuestionPrompt: "Passage 1: Breakthroughs in offshore wind turbine technology and grid storage capacity in the 21st century.",
			SampleAnswer:   "1. True; 2. False; 3. Not Given; 4. Grid Stability; 5. Kinetic Conversions",
			WordCount:      1200,
			DurationMins:   20,
			CreatedAt:      now.Add(-15 * 24 * time.Hour),
			UpdatedAt:      now,
		},
		{
			ID:             "prc_grm_004",
			Title:          "Grammar Master: Inversion in Conditionals (Had I known...)",
			Module:         "grammar",
			Difficulty:     "hard",
			QuestionPrompt: "Rewrite sentence using inverted structure: 'If the team had analyzed the data thoroughly, they would have prevented errors.'",
			SampleAnswer:   "Had the team analyzed the data thoroughly, they would have prevented errors.",
			WordCount:      50,
			DurationMins:   5,
			CreatedAt:      now.Add(-10 * 24 * time.Hour),
			UpdatedAt:      now,
		},
		{
			ID:             "prc_plc_005",
			Title:          "Diagnostic Placement Scoring: Vocabulary & Syntax Battery",
			Module:         "placement",
			Difficulty:     "medium",
			QuestionPrompt: "Select the most precise academic synonym for 'subsequent': A) Previous B) Following C) Concurrent D) Intermittent",
			SampleAnswer:   "B) Following",
			WordCount:      20,
			DurationMins:   10,
			CreatedAt:      now.Add(-5 * 24 * time.Hour),
			UpdatedAt:      now,
		},
	}

	for _, item := range seeds {
		m.items[item.ID] = item
	}
}

func (m *MemoryRepository) Create(ctx context.Context, item *PracticeContent) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.items[item.ID] = item
	return nil
}

func (m *MemoryRepository) GetByID(ctx context.Context, id string) (*PracticeContent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	item, exists := m.items[id]
	if !exists {
		return nil, ErrContentNotFound
	}
	cp := *item
	return &cp, nil
}

func (m *MemoryRepository) List(ctx context.Context, module, difficulty, search string) ([]*PracticeContent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	moduleLower := strings.ToLower(strings.TrimSpace(module))
	diffLower := strings.ToLower(strings.TrimSpace(difficulty))
	searchLower := strings.ToLower(strings.TrimSpace(search))

	res := []*PracticeContent{}
	for _, item := range m.items {
		if moduleLower != "" && moduleLower != "all" && strings.ToLower(item.Module) != moduleLower {
			continue
		}
		if diffLower != "" && diffLower != "all" && strings.ToLower(item.Difficulty) != diffLower {
			continue
		}
		if searchLower != "" {
			matchTitle := strings.Contains(strings.ToLower(item.Title), searchLower)
			matchPrompt := strings.Contains(strings.ToLower(item.QuestionPrompt), searchLower)
			if !matchTitle && !matchPrompt {
				continue
			}
		}
		cp := *item
		res = append(res, &cp)
	}
	return res, nil
}

func (m *MemoryRepository) Update(ctx context.Context, item *PracticeContent) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.items[item.ID]; !exists {
		return ErrContentNotFound
	}
	item.UpdatedAt = time.Now().UTC()
	m.items[item.ID] = item
	return nil
}

func (m *MemoryRepository) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.items[id]; !exists {
		return ErrContentNotFound
	}
	delete(m.items, id)
	return nil
}
