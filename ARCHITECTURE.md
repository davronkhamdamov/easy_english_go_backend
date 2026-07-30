# Easy IELTS Architecture Specification v1.0

> **Status**: FROZEN  
> **Date**: 2026-07-28  
> **Scope**: Complete platform architecture — 13 engines, 3 service tiers, 50+ API endpoints  
> **Rule**: No structural changes to this architecture without explicit approval.

---

## Table of Contents

1. [System Overview](#1-system-overview)
2. [Service Tiers & Deployment Topology](#2-service-tiers--deployment-topology)
3. [Design Principles](#3-design-principles)
4. [Naming Conventions](#4-naming-conventions)
5. [Dependency Rules](#5-dependency-rules)
6. [Data Model Registry](#6-data-model-registry)
7. [Engine Specifications (1–13)](#7-engine-specifications)
8. [API Boundary Map](#8-api-boundary-map)
9. [Data Flow & Event Architecture](#9-data-flow--event-architecture)
10. [Cross-Cutting Concerns](#10-cross-cutting-concerns)

---

## 1. System Overview

Easy IELTS is a multi-tier IELTS preparation platform with three service layers:

```mermaid
flowchart TB
    subgraph Client["Client Layer"]
        Flutter["Flutter Mobile App\n(iOS / Android)"]
    end

    subgraph Gateway["API Gateway (Go)"]
        GoGW["Go HTTP Server\nJWT · Rate Limiting · CORS · Logging\nPort 8080"]
    end

    subgraph Backend["Application Layer (Python)"]
        Django["Django DRF Backend\n13 Engines · 30+ Models\nPort 8001"]
        AI["Python AI Engine (FastAPI)\nGPT-4o · Whisper · Gemini · Antigravity SDK\nPort 8000"]
    end

    subgraph Storage["Storage Layer"]
        PostgreSQL["PostgreSQL\n(Primary Database)"]
    end

    Flutter --> GoGW
    GoGW --> Django
    Django --> AI
    Django --> PostgreSQL
    AI --> PostgreSQL
```

| Layer | Technology | Responsibility |
|:---|:---|:---|
| **Client** | Flutter (Dart) | Mobile UI, offline caching, audio recording |
| **API Gateway** | Go (`net/http`) | JWT auth, rate limiting, CORS, request logging, routing |
| **Application** | Django DRF (Python) | Business logic, 13 engines, ORM, REST API |
| **AI Engine** | FastAPI (Python) | GPT-4o writing eval, Whisper transcription, Gemini speaking eval, Antigravity memory synthesis |
| **Storage** | PostgreSQL | Persistent data for all models |

---

## 2. Service Tiers & Deployment Topology

### File System Layout

```
/root/easy/
├── ARCHITECTURE.md               # Frozen Architecture Specification
├── backend/django_app/           # Django DRF Application
│   ├── models.py                 # 30+ data models (single source of truth)
│   ├── serializers.py            # DRF serializers for all models
│   ├── views.py                  # Engines 1–8 ViewSets + service classes
│   ├── urls.py                   # DRF router (all API endpoint registration)
│   └── engines/                  # Engines 9–13 (modular architecture)
│       ├── __init__.py
│       ├── content_engine.py
│       ├── assessment_engine.py
│       ├── event_analytics_engine.py
│       ├── search_engine.py
│       └── content_recommendation_engine.py
├── services/ai_engine/           # Python AI Microservice
│   ├── ai_service.py             # AIService class (GPT-4o, Whisper, Gemini, Antigravity)
│   └── app.py                    # FastAPI endpoints
├── internal/server/              # Go API Gateway
│   └── router.go                 # HTTP server, middleware, route handlers
└── easy_english/lib/features/    # Flutter Mobile App
    ├── ai_coach/
    ├── dashboard/
    ├── grammar/
    ├── mock_exam/
    ├── placement_test/
    ├── sentence_builder/
    ├── speaking/
    ├── word_bank/
    └── writing/
```

### Service Boundaries

| Service | Port | Framework | Communication |
|:---|:---|:---|:---|
| Go Gateway | `8080` | `net/http` | Proxies to Django (`8001`) |
| Django Backend | `8001` | Django REST Framework | Direct DB access; HTTP calls to AI Engine (`8000`) |
| AI Engine | `8000` | FastAPI | Stateless; called by Django via HTTP |

---

## 3. Design Principles

### P1. Single Source of Truth
Every data entity has exactly ONE authoritative model definition in `models.py`. Engine modules may define new models but must register them in `models.py` via import.

### P2. Engine Autonomy
Each engine owns a defined set of responsibilities. No engine duplicates another engine's logic. Engines communicate through:
- **Service interfaces** (direct method calls within the same process)
- **Events** (via `EventBus.publish()`)
- **HTTP** (Django → AI Engine only)

### P3. Stateless Services by Default
Engine service classes (`ContentRegistryService`, `AssessmentService`, `SearchEngineService`, `AnalyticsService`, `ContentRecommendationEngine`) are stateless. They hold no instance state between requests. Data is persisted only when genuinely required.

### P4. Additive-Only Extension
New functionality is added as new files, new classes, or new methods. Existing models, views, and serializers are never modified destructively. Fields may be added; fields are never removed or renamed.

### P5. Graceful Degradation
All cross-engine calls are wrapped in `try/except`. If the EventBus is unavailable, practice logging still works. If the AI Engine is unreachable, assessment returns a fallback score. No single engine failure cascades to break the platform.

### P6. AI-First Architecture
The platform assumes AI evaluation is available for Writing, Speaking, and Memory Synthesis. Non-AI scoring (grammar exercises, reading, mock exams) uses deterministic algorithms. The AI Engine is the only service with external API dependencies (OpenAI, Google Gemini).

### P7. IELTS Domain Fidelity
All band scores follow official IELTS rounding rules: scores are rounded to the nearest 0.5. CEFR levels map to bands per the British Council standard. The 4-criteria evaluation structure (Task Achievement, Coherence & Cohesion, Lexical Resource, Grammatical Range & Accuracy) is preserved for all writing and speaking evaluations.

---

## 4. Naming Conventions

### Models
| Convention | Example | Rule |
|:---|:---|:---|
| Django models | `MockExamPaperModel` | `PascalCase` + `Model` suffix for domain models |
| User-facing models | `User`, `StudentProfile` | No `Model` suffix for identity/profile models |
| Result models | `MockExamResultModel`, `TestResult` | Append `Result` or `ResultModel` |
| Progress models | `UserGrammarTopicProgress`, `VocabularyMastery` | Prefix with `User` if per-user |
| Event models | `LearningEvent`, `AnalyticsDailySummary` | Descriptive noun, no `Model` suffix |

### Fields
| Convention | Example | Rule |
|:---|:---|:---|
| Primary keys | `id = UUIDField` or `id = CharField(PK)` | UUID for user-generated records; CharField for curated content |
| Foreign keys | `user = ForeignKey(User, ...)` | Singular noun matching the related model |
| JSON fields | `weakness_tags = JSONField(default=list)` | Plural noun; default to `list` or `dict` |
| Timestamps | `created_at`, `updated_at`, `last_reviewed_at` | `snake_case` + `_at` suffix |
| Bands/Scores | `band_score`, `overall_band`, `accuracy_rate` | `snake_case`; bands are `FloatField` |
| CEFR levels | `cefr_level = CharField(max_length=10)` | Values: `A1`, `A2`, `B1`, `B2`, `C1`, `C2` |

### Services & Engines
| Convention | Example | Rule |
|:---|:---|:---|
| Engine service classes | `ContentRegistryService`, `AssessmentService` | `PascalCase` + `Service` suffix |
| Engine business logic | `RecommendationEngine`, `LearningPathEngine` | `PascalCase` + `Engine` suffix |
| ViewSets | `ContentEngineViewSet`, `UnifiedSearchViewSet` | `PascalCase` + `ViewSet` suffix |
| Serializers | `WritingPromptSerializer`, `AssessmentResultSerializer` | `PascalCase` + `Serializer` suffix |

### API URLs
| Convention | Example | Rule |
|:---|:---|:---|
| Base path | `/api/v1/` | All endpoints under versioned prefix |
| Resource routes | `/api/v1/wordbank/`, `/api/v1/grammar/topics/` | Plural nouns, lowercase, hyphens for multi-word |
| Actions | `/api/v1/assessment/evaluate/` | Verb for non-CRUD actions |
| Nested resources | `/api/v1/content/writing-prompts/` | Parent/child with hyphens |

### Events
| Convention | Example | Rule |
|:---|:---|:---|
| Event types | `practice_completed`, `vocabulary_reviewed`, `badge_earned` | `snake_case`, past tense |
| Handler functions | `on_practice_completed(event)` | `on_` prefix + event type |

---

## 5. Dependency Rules

### Rule D1: No Circular Imports
Engines must not import each other's internal logic bidirectionally. The dependency graph is a **directed acyclic graph (DAG)**.

### Rule D2: Dependency Direction

```mermaid
flowchart TB
    Models["django_app.models\n(Foundation Layer)"] --> E1["Engine 1: Curriculum"]
    Models --> E2["Engine 2: Vocab Knowledge Graph"]
    Models --> E3["Engine 3: Unified Practice"]
    Models --> E4["Engine 4: Unified Progress"]
    Models --> E5["Engine 5: AI Memory"]
    Models --> E6["Engine 6: Recommendation (5-Tier)"]
    Models --> E7["Engine 7: Learning Path"]
    Models --> E8["Engine 8: Achievement & Motivation"]
    Models --> E9["Engine 9: Content"]
    Models --> E10["Engine 10: Assessment"]
    Models --> E11["Engine 11: Event & Analytics"]
    Models --> E12["Engine 12: Search"]
    Models --> E13["Engine 13: Content Recommendation"]
    
    E9 -->|"WritingPromptModel\nSpeakingPromptModel"| E12
    E9 -->|"WritingPromptModel\nSpeakingPromptModel"| E13
    E7 -->|"LearningPathEngine\n(deferred import)"| E13
    E3 -->|"PracticeAttemptService"| E11
    
    AI["AI Engine\n(FastAPI)"] -.->|"HTTP"| E10
    
    style Models fill:#1a1a2e,color:#e0e0e0,stroke:#00d4ff
    style AI fill:#1a1a2e,color:#e0e0e0,stroke:#ff6b6b
```

---

## 6. Data Model Registry

### Identity & Profile Models
- `User`: Primary user model extending `AbstractUser`.
- `StudentProfile`: Learner preferences, target overall & skill band scores, streak metrics, exam date.

### Content Models (Curated Educational Content)
- `WordBankItem`: Vocabulary word entries, phonetic transcriptions, CEFR level, definitions, collocations, idioms.
- `GrammarTopicModel`: Grammar topic nodes, prerequisite links, explanation rules, interactive exercises.
- `ReadingLessonModel`: IELTS reading passages categorized by Reading Skill taxonomy and CEFR level.
- `PodcastLessonModel`: Academic podcast audio lessons with timestamped transcript segments.
- `SentenceBuilderPromptModel`: Target word sentence construction prompts.
- `MockExamPaperModel`, `MockExamSectionModel`, `MockExamQuestionModel`: Full mock test paper structure.
- `WritingPromptModel`: Task 1 and Task 2 writing prompts with band criteria & sample responses.
- `SpeakingPromptModel`: Part 1, Part 2, and Part 3 speaking test simulation cards & follow-up questions.

### User Progress & Mastery Models
- `VocabularyMastery`: Granular SM-2 spaced-repetition memory retention records.
- `UserGrammarTopicProgress`: User mastery levels per grammar node.
- `GrammarMistakeHistory`: Error tracking across Writing, Speaking, Sentence Builder, and Exercises.
- `PracticeAttempt`: Unified ledger recording scores, accuracy rates, estimated band scores across all 10 practice types.

### AI & Intelligence Models
- `UserLearningMemory`: Synthesized long-term educational memory vector generated by AI Agent.
- `LearningEvent`: Real-time audit log of learning activities.
- `AnalyticsDailySummary`: Pre-computed daily aggregate metrics per user.

---

## 7. Engine Specifications (1–13)

1. **Curriculum Engine**: Manages stage & topic progression graph, unlocking logic, and roadmap structure.
2. **Vocabulary Knowledge Graph Engine**: Links vocabulary items to reading, listening, writing, speaking, and sentence builder exercises.
3. **Unified Practice Engine**: Standardized logging (`PracticeAttemptService`) across 10 module types.
4. **Unified Progress Engine**: Real-time progress analytics, band estimation curves, accuracy trends, weakness matrix.
5. **AI Memory Engine**: Long-term memory synthesis using Google Antigravity SDK (`UserLearningMemory`).
6. **Recommendation Engine (5-Tier)**: Prioritizes daily study focus across 5 tiers (Critical Weaknesses → Scheduled Reviews → Roadmap → AI Suggestions → Optional Practice).
7. **Learning Path Engine**: Generates personalized Today & Tomorrow daily study plans.
8. **Achievement & Motivation Engine**: Streak protection, milestone badges, and motivational cards.
9. **Content Engine**: Central registry for cross-model content querying, metadata filtering, and writing/speaking prompts.
10. **Assessment Engine**: Central scoring dispatcher routing evaluation to deterministic algorithms or AI microservice.
11. **Event & Analytics Engine**: Event-driven architecture (`EventBus`), async daily summary calculations, and activity feeds.
12. **Search Engine**: Unified search across all content models with full-text, trigram fuzzy matching, and filters.
13. **Content Recommendation Engine**: Difficulty-adaptive content item recommendation targeting zone of proximal development.

---

## 8. API Boundary Map

- `/api/v1/content/` — Unified Content Registry
- `/api/v1/assessment/evaluate/` — Centralized Assessment Scoring
- `/api/v1/analytics/events/` — Event & Analytics Engine
- `/api/v1/search/` — Unified Search Engine
- `/api/v1/content-recommendations/` — Content Item Recommendations
- `/api/v1/progress/` — Unified Progress Dashboard
- `/api/v1/recommendations/` — 5-Tier Priorities
- `/api/v1/learning_path/` — Daily Study Plans
- `/api/v1/curriculum/` — Curriculum Roadmap
- `/api/v1/vocabulary/graph/` — Knowledge Graph Navigation

---

## 9. Data Flow & Event Architecture

```
User Action ──► Assessment Engine ──► PracticeAttemptService ──► EventBus.publish()
                                                                       │
             ┌─────────────────────────────────────────────────────────┴────────────────────────────────────────┐
             ▼                                                         ▼                                        ▼
    LearningEvent Log                                         AnalyticsDailySummary                     Downstream Invalidations
   (Audit Trail)                                             (Daily Aggregate Metrics)               (Progress, Memory, Recs)
```

---

## 10. Cross-Cutting Concerns

- **Authentication**: JWT token authorization enforced at Go Gateway and Django DRF API boundaries.
- **Rate Limiting**: IP token bucket limiter in Go Gateway.
- **IELTS Band Rounding**: Standardized half-band rounding (`round_ielts_band`).
- **Resilience**: Fire-and-forget event bus handlers ensuring core practice submission never fails due to analytics errors.
