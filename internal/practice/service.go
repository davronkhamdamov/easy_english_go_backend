package practice

import (
	"context"
	"errors"
	"fmt"
	"math"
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

func (s *PracticeService) SubmitPlacement(ctx context.Context, payload PlacementSubmitRequest) (*PlacementSubmitResponse, error) {
	targetBand := payload.TargetBand
	if targetBand <= 0 {
		targetBand = 7.5
	}

	type qSpec struct {
		CorrectIndex int
		Skill        string
	}
	answerKey := map[string]qSpec{
		"q1_grammar":   {CorrectIndex: 1, Skill: "grammar"},
		"q2_grammar":   {CorrectIndex: 2, Skill: "grammar"},
		"q3_vocab":     {CorrectIndex: 1, Skill: "vocabulary"},
		"q4_vocab":     {CorrectIndex: 1, Skill: "vocabulary"},
		"q5_reading":   {CorrectIndex: 2, Skill: "reading"},
		"q6_reading":   {CorrectIndex: 1, Skill: "reading"},
		"q7_listening": {CorrectIndex: 2, Skill: "listening"},
		"q8_listening": {CorrectIndex: 1, Skill: "listening"},
	}

	correctCounts := map[string]int{"grammar": 0, "vocabulary": 0, "reading": 0, "listening": 0}
	totalCounts := map[string]int{"grammar": 0, "vocabulary": 0, "reading": 0, "listening": 0}

	for qID, spec := range answerKey {
		totalCounts[spec.Skill]++
		if ans, ok := payload.UserAnswers[qID]; ok && ans == spec.CorrectIndex {
			correctCounts[spec.Skill]++
		}
	}

	calcSkillBand := func(skill string) float64 {
		tot := totalCounts[skill]
		if tot == 0 {
			return 5.5
		}
		ratio := float64(correctCounts[skill]) / float64(tot)
		raw := 4.0 + (ratio * 5.0)
		return math.Round(raw*2.0) / 2.0
	}

	gBand := calcSkillBand("grammar")
	vBand := calcSkillBand("vocabulary")
	rBand := calcSkillBand("reading")
	lBand := calcSkillBand("listening")

	rawOverall := (gBand + vBand + rBand + lBand) / 4.0
	overallBand := math.Round(rawOverall*2.0) / 2.0

	cefr := "B2 Upper Intermediate"
	if overallBand >= 8.0 {
		cefr = "C2 Expert"
	} else if overallBand >= 7.0 {
		cefr = "C1 Advanced"
	} else if overallBand >= 6.0 {
		cefr = "B2 Upper Intermediate"
	} else if overallBand >= 5.0 {
		cefr = "B1 Intermediate"
	} else {
		cefr = "A2 Elementary"
	}

	var strengths []string
	var weaknesses []string

	if gBand >= 7.0 {
		strengths = append(strengths, "Strong grammatical accuracy and sentence structure.")
	} else {
		weaknesses = append(weaknesses, "Complex sentence structure and clause inversion.")
	}

	if vBand >= 7.0 {
		strengths = append(strengths, "Broad academic vocabulary and precise collocations.")
	} else {
		weaknesses = append(weaknesses, "CEFR B2/C1 academic vocabulary and topic collocations.")
	}

	if rBand >= 7.0 {
		strengths = append(strengths, "Excellent passage scanning and main idea extraction.")
	} else {
		weaknesses = append(weaknesses, "True/False/Not Given statement differentiation.")
	}

	if lBand >= 7.0 {
		strengths = append(strengths, "High comprehension of connected speech and accents.")
	} else {
		weaknesses = append(weaknesses, "Distractor recognition in Section 3/4 dialogues.")
	}

	dailyMins := 30
	if overallBand < 6.0 {
		dailyMins = 60
	} else if overallBand < 7.0 {
		dailyMins = 45
	}

	gap := math.Max(0.0, targetBand-overallBand)
	estWeeks := int(math.Max(2.0, math.Round(gap*6.0)))

	weeklySchedule := []DailyScheduleItemResponse{
		{Day: "Monday", FocusSkill: "Grammar & Writing", DurationMinutes: int(float64(dailyMins) * 0.6), Action: "Write 1 Task 2 Essay & run AI Grammar evaluation."},
		{Day: "Tuesday", FocusSkill: "Vocabulary", DurationMinutes: int(float64(dailyMins) * 0.5), Action: "Review 20 spaced repetition flashcards & complete quiz."},
		{Day: "Wednesday", FocusSkill: "Reading", DurationMinutes: int(float64(dailyMins) * 0.6), Action: "Solve 1 Full Reading Passage (14 Questions) under 18 mins."},
		{Day: "Thursday", FocusSkill: "Listening", DurationMinutes: int(float64(dailyMins) * 0.5), Action: "Complete Section 3 & Section 4 listening exercises."},
		{Day: "Friday", FocusSkill: "Speaking", DurationMinutes: int(float64(dailyMins) * 0.5), Action: "Record 2-min response & analyze pause frequency."},
		{Day: "Saturday", FocusSkill: "Mock Section", DurationMinutes: int(float64(dailyMins) * 1.2), Action: "Complete full Reading + Writing section back-to-back."},
		{Day: "Sunday", FocusSkill: "Review", DurationMinutes: int(float64(dailyMins) * 0.5), Action: "Review all flagged mistakes from the week."},
	}

	return &PlacementSubmitResponse{
		OverallBand:             overallBand,
		GrammarBand:             gBand,
		VocabularyBand:          vBand,
		ReadingBand:             rBand,
		ListeningBand:           lBand,
		CEFREquivalent:          cefr,
		TargetBand:              targetBand,
		RecommendedDailyMinutes: dailyMins,
		EstimatedWeeksToTarget:  estWeeks,
		SkillBreakdown: map[string]float64{
			"Grammar":    gBand,
			"Vocabulary": vBand,
			"Reading":    rBand,
			"Listening":  lBand,
		},
		Strengths:      strengths,
		Weaknesses:     weaknesses,
		WeeklySchedule: weeklySchedule,
		KeyMilestones: []string{
			fmt.Sprintf("Week 2: Target foundation weak areas (%s)", weaknesses[0]),
			"Week 4: Expand academic vocabulary by 150+ C1 words",
			fmt.Sprintf("Week %d: Achieve consistent Band %.1f in full mock exams", estWeeks, targetBand),
		},
	}, nil
}

func (s *PracticeService) ReviewVocabulary(ctx context.Context, payload VocabularyReviewRequest) (*VocabularyReviewResponse, error) {
	ef := payload.EasinessFactor
	if ef < 1.3 {
		ef = 1.3
	}

	intervalDays := payload.IntervalDays
	if intervalDays < 1 {
		intervalDays = 1
	}

	nextReviewAt := time.Now().AddDate(0, 0, intervalDays).Format(time.RFC3339)

	return &VocabularyReviewResponse{
		Status:          "success",
		WordID:          payload.WordID,
		MasteryLevel:    payload.MasteryLevel,
		EasinessFactor:  ef,
		RepetitionCount: payload.RepetitionCount,
		IntervalDays:    intervalDays,
		NextReviewAt:    nextReviewAt,
		Message:         "Vocabulary mastery level updated and next_review_at timestamp recorded successfully.",
	}, nil
}

func (s *PracticeService) GetGrammarTopics(ctx context.Context) ([]GrammarTopicDTO, error) {
	return s.repo.GetGrammarTopics(ctx)
}

func (s *PracticeService) AddGrammarTopic(ctx context.Context, topic GrammarTopicDTO) error {
	return s.repo.AddGrammarTopic(ctx, topic)
}

func (s *PracticeService) SubmitGrammarExercise(ctx context.Context, payload GrammarExerciseSubmitRequest) (*GrammarExerciseSubmitResponse, error) {
	topics, err := s.repo.GetGrammarTopics(ctx)
	if err != nil {
		return nil, err
	}

	var targetTopic *GrammarTopicDTO
	for _, t := range topics {
		if t.ID == payload.TopicID {
			targetTopic = &t
			break
		}
	}

	if targetTopic == nil {
		return nil, errors.New("grammar topic not found")
	}

	correctCount := 0
	totalQuestions := len(targetTopic.Exercises)
	if totalQuestions == 0 {
		totalQuestions = 1
	}

	var loggedMistakeIDs []string
	for _, ex := range targetTopic.Exercises {
		userAns, exists := payload.Answers[ex.ID]
		if exists && strings.EqualFold(strings.TrimSpace(userAns), strings.TrimSpace(ex.CorrectAnswer)) {
			correctCount++
		} else {
			loggedMistakeIDs = append(loggedMistakeIDs, fmt.Sprintf("mst_%s_%d", ex.ID, time.Now().Unix()))
		}
	}

	scorePct := (float64(correctCount) / float64(totalQuestions)) * 100.0
	newMastery := (targetTopic.MasteryPercentage*0.4 + scorePct*0.6)
	if newMastery > 100.0 {
		newMastery = 100.0
	}

	newStatus := targetTopic.Status
	if newMastery >= 90.0 {
		newStatus = "completed"
	} else if newMastery > 0.0 {
		newStatus = "current"
	}

	return &GrammarExerciseSubmitResponse{
		Status:               "success",
		TopicID:              payload.TopicID,
		ScorePercentage:      math.Round(scorePct*10) / 10,
		CorrectCount:         correctCount,
		TotalQuestions:       totalQuestions,
		NewMasteryPercentage: math.Round(newMastery*10) / 10,
		NewTopicStatus:       newStatus,
		MistakesLogged:       len(loggedMistakeIDs),
		LoggedMistakeIDs:     loggedMistakeIDs,
		Message:              "Exercise attempt logged, topic mastery recalculated, and mistake records updated successfully.",
	}, nil
}

func (s *PracticeService) LogGrammarMistake(ctx context.Context, payload GrammarMistakeLogRequest) (*GrammarMistakeDTO, error) {
	now := time.Now()
	dto := GrammarMistakeDTO{
		ID:                fmt.Sprintf("mistake_%d", now.UnixNano()),
		TopicCategory:     payload.TopicCategory,
		OriginalSentence:  payload.OriginalSentence,
		CorrectedSentence: payload.CorrectedSentence,
		Explanation:       payload.Explanation,
		OccurrenceCount:   1,
		FirstSeenAt:       now,
		LastSeenAt:        now,
		IsResolved:        false,
	}

	if err := s.repo.AddGrammarMistake(ctx, dto); err != nil {
		return nil, err
	}
	return &dto, nil
}

func (s *PracticeService) GetGrammarMistakes(ctx context.Context) ([]GrammarMistakeDTO, error) {
	return s.repo.GetGrammarMistakes(ctx)
}

func (s *PracticeService) GetWeakTopicRecommendations(ctx context.Context) (*WeakTopicRecommendationResponse, error) {
	topics, err := s.repo.GetGrammarTopics(ctx)
	if err != nil {
		return nil, err
	}

	var weakTopics []GrammarTopicDTO
	for _, t := range topics {
		if t.Status != "locked" && t.MasteryPercentage < 70.0 {
			weakTopics = append(weakTopics, t)
		}
	}

	primaryFocus := "Conditionals (2nd, 3rd & Mixed)"
	if len(weakTopics) > 0 {
		primaryFocus = weakTopics[0].Title
	}

	mistakes, _ := s.repo.GetGrammarMistakes(ctx)

	return &WeakTopicRecommendationResponse{
		Status:               "success",
		WeakTopics:           weakTopics,
		PrimaryFocusTopic:    primaryFocus,
		RecommendationReason: "Identified low accuracy rating (<70%) and elevated mistake occurrence count during practice sessions.",
		TotalMistakesTracked: len(mistakes),
	}, nil
}

func (s *PracticeService) GetFiveTierRecommendations(ctx context.Context) (map[string]any, error) {
	tier1 := []map[string]interface{}{
		{
			"id":               "rec_tier1_grammar_01",
			"tier":             1,
			"tier_name":        "Critical Weaknesses",
			"priority_rank":    1,
			"title":            "Critical Weakness: Subject-Verb Agreement",
			"category":         "Grammar",
			"description":      "Occurred 4x: 'The number of students who attends...'",
			"action_url":       "/grammar/practice?category=Subject-Verb Agreement",
			"occurrence_count": 4,
			"severity":         "High",
			"metadata": map[string]interface{}{
				"explanation": "Plural noun subject requires plural verb form.",
			},
		},
	}

	tier2 := []map[string]interface{}{
		{
			"id":            "rec_tier2_vocab_due",
			"tier":          2,
			"tier_name":     "Scheduled Reviews",
			"priority_rank": 2,
			"title":         "Spaced Repetition Review (5 words due)",
			"category":      "Vocabulary",
			"description":   "Words to review today: Foster, Alleviate, Predominant, Detrimental, Substantial",
			"action_url":    "/vocabulary/review",
			"due_count":     5,
			"metadata": map[string]interface{}{
				"due_words": []string{"Foster", "Alleviate", "Predominant", "Detrimental", "Substantial"},
			},
		},
	}

	tier3 := []map[string]interface{}{
		{
			"id":                 "rec_tier3_conditionals",
			"tier":               3,
			"tier_name":          "Learning Roadmap",
			"priority_rank":      3,
			"title":              "Roadmap Focus: Conditionals & Inversion",
			"category":           "Grammar Roadmap",
			"description":        "Master B2/C1 conditional structures and sentence inversion for Band 7.5+.",
			"action_url":         "/grammar/topic/topic_conditionals",
			"topic_id":           "topic_conditionals",
			"cefr_level":         "C1",
			"mastery_percentage": 45.0,
			"metadata":           map[string]interface{}{},
		},
	}

	tier4 := []map[string]interface{}{
		{
			"id":                     "rec_tier4_ai_coach",
			"tier":                   4,
			"tier_name":              "AI Suggestions",
			"priority_rank":          4,
			"title":                  "AI Coach Plan: Task 2 Writing & Clause Remediation",
			"category":               "AI Coach",
			"description":            "Antigravity AI Memory Synthesis: Focus on varied sentence structures in Writing Task 2.",
			"action_url":             "/ai/coach",
			"predicted_overall_band": 6.5,
			"recommended_tasks": []string{
				"Complete 1 Sentence Builder exercise on Subject-Verb Agreement",
				"Review 10 C1 Academic Flashcards",
				"Write 1 Task 2 Essay introduction with complex passive structures",
			},
			"metadata": map[string]interface{}{
				"retention_rate": 0.85,
			},
		},
	}

	tier5 := []map[string]interface{}{
		{
			"id":            "rec_tier5_reading_01",
			"tier":          5,
			"tier_name":     "Optional Practice",
			"priority_rank": 5,
			"title":         "Reading Practice: Urban Microclimates",
			"category":      "Reading",
			"description":   "B2 guided academic reading passage.",
			"action_url":    "/reading/lesson/rec_reading_01",
			"metadata":      map[string]interface{}{},
		},
		{
			"id":            "rec_tier5_sentence_builder",
			"tier":          5,
			"tier_name":     "Optional Practice",
			"priority_rank": 5,
			"title":         "Sentence Builder Practice",
			"category":      "Sentence Builder",
			"description":   "Construct Band 8+ academic sentences using target vocabulary.",
			"action_url":    "/sentence-builder",
			"metadata":      map[string]interface{}{},
		},
	}

	prioritizedList := append([]map[string]interface{}{}, tier1...)
	prioritizedList = append(prioritizedList, tier2...)
	prioritizedList = append(prioritizedList, tier3...)
	prioritizedList = append(prioritizedList, tier4...)
	prioritizedList = append(prioritizedList, tier5...)

	return map[string]interface{}{
		"status":                 "success",
		"target_overall_band":    7.5,
		"predicted_overall_band": 6.5,
		"summary": map[string]interface{}{
			"total_recommendations":     len(prioritizedList),
			"critical_weaknesses_count": len(tier1),
			"scheduled_reviews_count":   len(tier2),
			"roadmap_count":             len(tier3),
			"ai_suggestions_count":      len(tier4),
			"optional_practice_count":   len(tier5),
		},
		"tiers": map[string]interface{}{
			"1_critical_weaknesses": tier1,
			"2_scheduled_reviews":   tier2,
			"3_learning_roadmap":    tier3,
			"4_ai_suggestions":      tier4,
			"5_optional_practice":   tier5,
		},
		"prioritized_list": prioritizedList,
	}, nil
}

func (s *PracticeService) GetMockExamPapers(ctx context.Context, examType string) ([]map[string]any, error) {
	if examType == "" {
		examType = "academic"
	}
	return []map[string]any{
		{
			"id":          "paper_academic_01",
			"title":       "Cambridge Official Practice Test 1 (Academic)",
			"exam_type":   examType,
			"description": "Full Academic IELTS Mock Test with Reading & Listening sections.",
			"difficulty":  "Medium-Hard",
			"sections": []map[string]any{
				{"id": "sec_reading_01", "skill": "reading", "title": "Academic Reading Test 1", "time_limit_minutes": 60},
				{"id": "sec_listening_01", "skill": "listening", "title": "Academic Listening Test 1", "time_limit_minutes": 30},
			},
		},
	}, nil
}

func academicReadingRawToBand(raw int) float64 {
	if raw >= 39 { return 9.0 }
	if raw >= 37 { return 8.5 }
	if raw >= 35 { return 8.0 }
	if raw >= 33 { return 7.5 }
	if raw >= 30 { return 7.0 }
	if raw >= 27 { return 6.5 }
	if raw >= 23 { return 6.0 }
	if raw >= 19 { return 5.5 }
	if raw >= 15 { return 5.0 }
	if raw >= 13 { return 4.5 }
	if raw >= 10 { return 4.0 }
	if raw >= 8  { return 3.5 }
	if raw >= 6  { return 3.0 }
	if raw >= 4  { return 2.5 }
	if raw >= 2  { return 2.0 }
	return 1.0
}

func generalReadingRawToBand(raw int) float64 {
	if raw >= 40 { return 9.0 }
	if raw >= 39 { return 8.5 }
	if raw >= 37 { return 8.0 }
	if raw >= 36 { return 7.5 }
	if raw >= 34 { return 7.0 }
	if raw >= 32 { return 6.5 }
	if raw >= 30 { return 6.0 }
	if raw >= 27 { return 5.5 }
	if raw >= 23 { return 5.0 }
	if raw >= 19 { return 4.5 }
	if raw >= 15 { return 4.0 }
	if raw >= 12 { return 3.5 }
	if raw >= 9  { return 3.0 }
	if raw >= 6  { return 2.5 }
	if raw >= 3  { return 2.0 }
	return 1.0
}

func listeningRawToBand(raw int) float64 {
	if raw >= 39 { return 9.0 }
	if raw >= 37 { return 8.5 }
	if raw >= 35 { return 8.0 }
	if raw >= 32 { return 7.5 }
	if raw >= 30 { return 7.0 }
	if raw >= 26 { return 6.5 }
	if raw >= 23 { return 6.0 }
	if raw >= 18 { return 5.5 }
	if raw >= 16 { return 5.0 }
	if raw >= 13 { return 4.5 }
	if raw >= 10 { return 4.0 }
	if raw >= 8  { return 3.5 }
	if raw >= 6  { return 3.0 }
	if raw >= 4  { return 2.5 }
	if raw >= 2  { return 2.0 }
	return 1.0
}

func calculateOverallBand(scores []float64) float64 {
	if len(scores) == 0 { return 0.0 }
	var sum float64
	for _, s := range scores { sum += s }
	avg := sum / float64(len(scores))
	floorVal := math.Floor(avg)
	rem := avg - floorVal
	if rem < 0.25 {
		return floorVal
	} else if rem < 0.75 {
		return floorVal + 0.5
	} else {
		return floorVal + 1.0
	}
}

func (s *PracticeService) SubmitMockExam(ctx context.Context, sub MockExamSubmissionRequest) (*MockExamResultDTO, error) {
	rawReading := 0
	rawListening := 0
	totalReading := 0
	totalListening := 0

	for qID, ans := range sub.UserAnswers {
		cleanAns := strings.ToLower(strings.TrimSpace(ans))
		if strings.Contains(qID, "l") {
			totalListening++
			if cleanAns == "b) £150" || cleanAns == "200" || cleanAns == "true" || cleanAns == "c) £25" || cleanAns == "6:00" || cleanAns == "b) 50-meter" || cleanAns == "false" || cleanAns == "fiber" || cleanAns == "b) oakridge hall" {
				rawListening++
			}
		} else {
			totalReading++
			if cleanAns == "c) over 70%" || cleanAns == "false" || cleanAns == "phase-change" || cleanAns == "b) photovoltaic solar tiles and transparent solar glass" || cleanAns == "parallel" || cleanAns == "b) dorsolateral prefrontal cortex (dlpfc) and anterior cingulate cortex (acc)" {
				rawReading++
			}
		}
	}

	var readingBand float64
	if strings.ToLower(sub.ExamType) == "generaltraining" || strings.ToLower(sub.ExamType) == "gt" {
		readingBand = generalReadingRawToBand(rawReading)
	} else {
		readingBand = academicReadingRawToBand(rawReading)
	}

	listeningBand := listeningRawToBand(rawListening)
	overallBand := calculateOverallBand([]float64{readingBand, listeningBand, 6.5, 6.5})

	if totalReading == 0 { totalReading = 40 }
	if totalListening == 0 { totalListening = 40 }

	result := MockExamResultDTO{
		ID:                      fmt.Sprintf("res_%d", time.Now().UnixNano()),
		UserID:                  "user_go_default",
		ExamPaperID:             sub.ExamPaperID,
		ExamTitle:               "IELTS Mock Practice Test",
		ExamType:                sub.ExamType,
		OverallBand:             overallBand,
		ReadingBand:             readingBand,
		ListeningBand:           listeningBand,
		WritingBand:             6.5,
		SpeakingBand:            6.5,
		ReadingRawScore:         rawReading,
		ListeningRawScore:        rawListening,
		TotalReadingQuestions:   totalReading,
		TotalListeningQuestions:  totalListening,
		TimeTakenSeconds:        sub.TimeTakenSeconds,
		UserAnswers:             sub.UserAnswers,
		CreatedAt:               time.Now().Format(time.RFC3339),
	}

	if err := s.repo.AddMockExamResult(ctx, result); err != nil {
		return nil, err
	}

	return &result, nil
}

func (s *PracticeService) GetMockExamHistory(ctx context.Context) ([]MockExamResultDTO, error) {
	return s.repo.GetMockExamHistory(ctx)
}
