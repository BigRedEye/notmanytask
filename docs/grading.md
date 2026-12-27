# Manual tasks and course marks

Set a positive integer `scoring.maxMark` in v2 deadlines to enable course
marks. Each manual task has a positive integer maximum and uses the same
scoring groups as homework.

```yaml
scoring:
  maxMark: 10
  defaultGroup: homework
  policies:
  - {name: hard, kind: linear, spec: {after: 1h, multiplier: 0}}
  groups:
  - {name: homework, weight: 4, policy: hard}
  - {name: exam, weight: 6}
assignments:
- title: Practice
  deadline: 01-12-2026 23:59
  tasks:
  - {task: exercise, score: 100}
- title: Colloquiums
  group: exam
  tasks:
  - {task: exam/first, score: 10, kind: manual}
  - {task: exam/second, score: 10, kind: manual, default: auto}
```

Only a teacher's record can override a manual task's default. Pipelines,
merge requests, flags and deadline penalties have no effect.

| Record | Result |
|---|---|
| Missing or reset | Use `default`, which is `pending` unless set to `auto` |
| Explicit `pending` | Attendance recorded, automatic credit disabled until graded or reset |
| Score from zero to the task maximum, up to two decimal places | Use the recorded score even if it lowers the mark |

## Calculation

Each scored task contributes `points × group weight / group maxScore`.
The group denominator defaults to the sum of all task maxima, including
automatic and pending tasks. A group can award extra credit. For example,
3250 points in a group with weight 3 and `maxScore: 3000` contribute 3.25.

While any manual task is pending, the course mark and automatic scores are provisional.
Otherwise, let `S` be the sum of known contributions, including bonuses,
`M` be `maxMark`, and `A` be the combined weight of the automatic tasks.
Each task's weight is its contribution at full credit. All automatic tasks
together must weigh less than `M`, even when no records exist.

The raw mark is `S × M / (M − A)`. Each automatic task gets the same
fraction `S / (M − A)` of its maximum, capped at full credit. Extra credit
can take the raw average above the scale even when automatic scores are
capped. Round the raw mark once, with halves up, and limit it to `0…M`.
The scorer recomputes automatic scores whenever the inputs change.

In the example, 70 homework points and 7 on the first colloquium give
`S = 2.8 + 2.1 = 4.9`. An automatic second colloquium gives `4.9 / 0.7 = 7`.
An explicit zero gives `4.9`, rounded to 5.

## Standings

The public standings show every student's homework, manual scores and
final mark without requiring a login. The Tasks page, retakes and the
standings API use the same calculation. Standings are ordered by
`FinalMark` descending, then by name.

The Tasks page shows the score, weight and contribution of each manual task
and one homework subtotal per scoring group. In a mixed group, the homework
row uses the points left on the group's scale after reserving the manual
task maxima. If these cover the entire scale, homework earns extra credit
and its row shows the sum of the homework maxima. All contributions still
use the same group denominator.

- With `maxMark`, `FinalMark` is the rounded course mark. The API also
  returns `Breakdown` with the contributions and the raw `Accumulated`
  mark. While a manual task is pending, `FinalMark` is 0 and `Accumulated`
  is null. A recorded zero counts as a graded task.
- Manual task statuses are `scored`, `auto` and `pending`. Unresolved
  automatic and pending tasks have zero points in totals and a null
  score in the breakdown.
- `Score` includes all tasks. Manual scores, automatic scores and totals can be
  fractional. Update clients that read these fields as integers before
  enabling automatic tasks. `MaxScore` sums the task maxima.
- Courses without `maxMark` keep an unrounded weighted sum in
  `FinalMark` and use the existing `showMarks` setting. Homework points
  are grouped before weighting so that equal totals tie across weeks.

## Entering grades

Set `grading.tokens` on the server to a list of teacher tokens, or set
`NMT_GRADING_TOKENS` to a comma-separated list. With no tokens configured,
manual writes are disabled. Teacher tokens allow grades and standings for
this server. Keep them separate from `testing.tokens` and out of student CI.

Set `NOTMANYTASK_TOKEN` in the teacher's shell and choose the course with
`NOTMANYTASK_ENDPOINT` or `--endpoint` (default `https://cpp-hse.net`).
Use the final server URL directly. The client does not follow redirects.
The commands below use the example tasks above and the default group
`hse`. Pass `--group` to select another group.

For one task, create a CSV file with this header and one row per student.

```csv
login,score
alice,6.75
bob,0
```

```sh
nmt grade import --task exam/first --dry-run first.csv
nmt grade import --task exam/first first.csv
nmt grade set --task exam/second --user alice --pending
nmt grade set --task exam/second --user alice --score 0
nmt grade reset --task exam/second --user alice
nmt dump standings > standings.tsv
```

For multiple tasks, omit `--task` and use the header `login,task,score`.
Use `-` as the filename for stdin. Enter a score in the task's range with
up to two decimal places, `pending` or `reset`. The CLI accepts `6.75` or
`6,75`. Quote decimal commas in CSV, for example `alice,"6,75"`.
Omitted rows keep their previous values.
An empty score, unknown student, wrong group, non-manual task, duplicate
login/task pair or invalid score rejects the entire file.

All three grade commands print the previous and requested values as TSV.
`--dry-run` validates the same batch without writing. An actual import checks
the batch again and commits all rows together. The standings dump uses
`FinalMark` from the server and appends a `<task>:status` column for every
manual task, so an automatic score remains distinguishable from a recorded
one. Check for `pending` before submitting final marks.

### HTTP API

Send a JSON body to `POST /api/grades` with the teacher token in the
`Token` header. The same endpoint accepts one grade or a batch.

```json
{
  "group": "hse",
  "dry_run": true,
  "grades": [
    {"login": "alice", "task": "exam/first", "score": 6.75},
    {"login": "alice", "task": "exam/second", "action": "pending"},
    {"login": "bob", "task": "exam/second", "action": "reset"}
  ]
}
```

Supply exactly one of `score` and `action` per entry. Omit `dry_run` or set
it to `false` to apply the batch. Successful responses include `ok: true`
and a `changes` list with login, task, before and after values. Read the
resulting course marks from `GET /api/standings?group=hse`.

## Records

At startup, the server migrates `overridden_scores.score` from `bigint`
to `numeric(21,2)`. Existing whole scores keep their values. Back up the
database before upgrading. An older server can migrate this column back
to an integer and round fractional grades.

The flag and override endpoints cannot set manual grades. Records are
keyed by GitLab login and task name. The server rejects a name used for
both a manual and a submission-based task across groups. Use fresh names
when changing task kinds to avoid reusing old records.

[Rendering](render.md) skips manual task directories. Keep student
records out of the deadlines files and the course repository.
