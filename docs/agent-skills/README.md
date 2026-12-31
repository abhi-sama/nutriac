# Official Nutria agent skills

Six portable [Agent Skills](https://agentskills.io/specification) teach an
agent to write, verify, optimize and safely run regular Nutria programs. They
target the ordinary native release, with v0.58.0 as the initial tested baseline.
Install only the skills relevant to your task; do not assume source-build
features exist in the installed binary.

| Skill | Use when | Try this prompt |
| --- | --- | --- |
| [write-nutria](../../.agents/skills/write-nutria/SKILL.md) | Authoring or porting Nutria | Use the write-nutria skill to implement a retry policy with an enum, a record and explicit transitions. |
| [test-nutria](../../.agents/skills/test-nutria/SKILL.md) | Proving behavior, fixing regressions | Use test-nutria to cover every finite state and event and capture the exact replay of failures. |
| [optimize-nutria](../../.agents/skills/optimize-nutria/SKILL.md) | Improving runtime or allocation costs | Use optimize-nutria to benchmark a List scan versus a Set index, preserving duplicates. |
| [nutria-io](../../.agents/skills/nutria-io/SKILL.md) | Validating data and handling host I/O | Use nutria-io to aggregate a JSON stream with no partial report on malformed input. |
| [nutria-policy](../../.agents/skills/nutria-policy/SKILL.md) | Checking an agent-proposed action | Use nutria-policy to reject stale approvals and blocking findings before proposing a release. |
| [nutria-embed](../../.agents/skills/nutria-embed/SKILL.md) | Embedding in Go | Use nutria-embed to grant an approved action only for the exact revision, and test denial without writes. |

## Adopt in your project

Install Nutria from the [Quickstart](https://nutrialang.org/quickstart/).
Download a full skills archive or an individual skill from a trusted pinned
revision. Extract complete skill directories (including `.nutria-tests.json`
fixtures, references and optional `agents/openai.yaml` metadata). Copy them
into your project's `.agents/skills/` directory or the location supported by
your agent. GitHub Copilot also supports `.github/skills/`; use one location
rather than duplicating instructions. Verify paths and names before replacing
an existing skill. Installing a skill does not grant tool or host authority.

For a source checkout of this repository:

```sh
# In your own project, after reviewing the pinned checkout:
mkdir -p .agents/skills
cp -R /path/to/nutriac/.agents/skills/write-nutria .agents/skills/
```

The [Agent Skills specification](https://agentskills.io/specification) and
[GitHub Copilot setup guide](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-skills)
describe discovery and installation. Client-specific commands vary; whole-folder
installation is the portable fallback. For a single-skill ZIP, move the
extracted skill folder into the selected directory.

## Verify and distribute

Use Python 3.9+ and a trusted, compatible Nutria CLI. In a source checkout:

```sh
python3 scripts/verify-agent-skills.py --nutria /path/to/nutria
python3 scripts/verify-agent-skills.py --nutria /path/to/nutria --go go --repo .
python3 scripts/package-agent-skills.py --out /path/to/skills-output
```

The verifier checks exact native export lookup, formatting, checker results,
ordinary and generated tests, negative permission and JSON cases, timing-helper
output parity and the policy's inferred effects. The optional Go check copies
its example to a temporary directory and tests exact-host grants, operational
failure and canceled context without altering the original sample. CI uses its
own checkout as the Go dependency; a downstream copy pins v0.58.0. The benchmark
helper measures cold native process time, not allocations or peak RSS.

The packager produces `nutria-agent-skills.zip`, one ZIP per skill,
a SHA-256 checksum list and `catalog.json` from the same source. The JSON includes
the source commit, whether the checkout is modified, skill descriptions,
sample prompts and exact archive hashes. A modified checkout is for development
only. Publish from a clean reviewed revision. No compiled runtime or experimental
skill is included.

## Website and release workflow

After the PR is merged, generate the catalog and downloads from the signed
release source (or explicitly label a main-branch preview). The website's
Agent Skills page should display the generated text, compatibility and the
example prompts, link the individual skill source and archive, and offer the
complete ZIP and checksums. Keep GitHub the sole source of skill instructions;
do not maintain separate copies in website HTML. Do not publish automatically
from an unreviewed branch.

## Evaluate agent behavior

For agent-quality evaluation, use fresh downstream projects, not this
repository. Run the same tasks with and without installed skills, with the
same model, budget, tools and Nutria version. Record actual `check` / `test`
results, behavior on adversarial inputs and grants, runtime and steps where
measured, and tokens/tool attempts. Include a negative task where the agent
must not use Nutria or must not grant access. Do not equate passing bundled
examples with a claim of improved model performance.

A skill remains supported when its examples, compatibility witnesses, and
links are maintained alongside the runtime. Keep instructions short and
put detailed material in references; each installed folder must stand alone.
