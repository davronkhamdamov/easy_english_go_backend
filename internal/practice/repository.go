package practice

import (
	"context"
	"strings"
	"sync"
	"time"
)

// MemoryRepository implements Repository interface in memory.
type MemoryRepository struct {
	mu              sync.RWMutex
	items           map[string]*PracticeContent
	grammarTopics   []GrammarTopicDTO
	grammarMistakes []GrammarMistakeDTO
	mockExamResults []MockExamResultDTO
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		items:           make(map[string]*PracticeContent),
		grammarTopics:   make([]GrammarTopicDTO, 0),
		grammarMistakes: make([]GrammarMistakeDTO, 0),
		mockExamResults: make([]MockExamResultDTO, 0),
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

func (m *MemoryRepository) GetGrammarTopics(ctx context.Context) ([]GrammarTopicDTO, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	res := make([]GrammarTopicDTO, len(m.grammarTopics))
	copy(res, m.grammarTopics)
	return res, nil
}

func (m *MemoryRepository) AddGrammarTopic(ctx context.Context, topic GrammarTopicDTO) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grammarTopics = append(m.grammarTopics, topic)
	return nil
}

func (m *MemoryRepository) GetGrammarMistakes(ctx context.Context) ([]GrammarMistakeDTO, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	res := make([]GrammarMistakeDTO, len(m.grammarMistakes))
	copy(res, m.grammarMistakes)
	return res, nil
}

func (m *MemoryRepository) AddGrammarMistake(ctx context.Context, mistake GrammarMistakeDTO) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grammarMistakes = append(m.grammarMistakes, mistake)
	return nil
}

func (m *MemoryRepository) GetMockExamHistory(ctx context.Context) ([]MockExamResultDTO, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	res := make([]MockExamResultDTO, len(m.mockExamResults))
	copy(res, m.mockExamResults)
	return res, nil
}

func (m *MemoryRepository) AddMockExamResult(ctx context.Context, res MockExamResultDTO) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mockExamResults = append(m.mockExamResults, res)
	return nil
}
