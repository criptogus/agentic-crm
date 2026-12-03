# Alpha validation

Validated on macOS arm64 with Go 1.27.1. `scripts/verify.py` runs race-enabled
unit/contract tests, go vet, native build, synthetic second-brain/alternate schemas,
native initialization, an expected empty-scan failure and Linux amd64 cross-build.
Actual aggregate report is local at artifacts/verify.json (not committed).

Rendered browser checks: native person creation, linked opportunity, amount edit,
stage movement and draft persistence. Checked 1440/768/360 px layouts, no horizontal
overflow at 1440/360, keyboard Enter/Tab/Escape and dialog focus return on cancel.
Fixed hidden stats appearing on other views. No full accessibility audit performed.

Real local Markdown integration was checked read-only with private config and
private diagnostic report outside this repository. Counts and paths are omitted
from public artifacts. This did not validate hosted GrokBot or external writes.

Semantic scope review used Jev on a short synthetic implementation summary only;
no vault content was sent. Advisory findings do not replace tests or runtime checks.
