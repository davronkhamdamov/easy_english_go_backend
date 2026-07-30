Easy IELTS Refactoring Task (Architecture Preserving)

The Easy IELTS architecture (v1.0) is frozen.

Your task is to refactor the codebase without changing any functionality, business logic, API behavior, database schema, or user experience.

This is a structural refactoring only.

Goals

1. Split large files into packages

Refactor:

* models.py → models/
* serializers.py → serializers/
* views.py → views/

Group files by domain, for example:

* auth
* curriculum
* grammar
* vocabulary
* reading
* listening
* writing
* speaking
* practice
* assessment
* analytics
* subscriptions

Use Django package conventions (__init__.py) so imports remain clean.

⸻

2. Introduce a Repository Layer

Create a repository layer between services and Django ORM.

New architecture:

View
    ↓
Service / Engine
    ↓
Repository
    ↓
Model

Repositories should contain database queries only.

Business logic must remain inside Services/Engines.

⸻

3. AI Provider Abstraction

Replace direct dependencies on specific AI providers with a common interface.

Example:

AIProvider
├── OpenAIProvider
├── GeminiProvider
├── ClaudeProvider

The rest of the system should depend only on AIProvider, not individual vendors.

⸻

4. API Versioning

Document and organize API versioning.

Maintain /api/v1/ exactly as it is.

Prepare the project for future /api/v2/ without changing existing endpoints.

⸻

5. Standardize API Errors

Use one consistent API error response format across the project.

Do not change success responses.

⸻

6. Add Background Job Structure

Separate asynchronous tasks from synchronous request handling.

Examples:

* AI memory synthesis
* Recommendation rebuilding
* Analytics aggregation
* Notifications
* Daily summaries

Do not change current behavior.

⸻

7. Add Caching Layer

Introduce reusable caching services for read-heavy resources.

Do not change business logic.

⸻

Constraints

* Do not modify business rules.
* Do not change API contracts.
* Do not rename endpoints.
* Do not modify database tables unless absolutely required for refactoring.
* Do not redesign the architecture.
* Preserve compatibility with all 13 engines.
* Keep backward compatibility with existing Flutter, Go Gateway, and AI services.

Before making any structural change, explain why it is necessaryP1+r6B32=1B4F51\P1+r6B33=1B4F52\P1+r6B34=1B4F53\. If any refactoring could affect behavior or compatibility, stop and ask for approval first.
