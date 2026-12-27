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
| Integer from zero to the task maximum | Use the recorded score even if it lowers the mark |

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
- `Score` includes all tasks. Automatic scores and totals can be
  fractional. Update clients that read these fields as integers before
  enabling automatic tasks. `MaxScore` sums the task maxima.
- Courses without `maxMark` keep an unrounded weighted sum in
  `FinalMark` and use the existing `showMarks` setting. Homework points
  are grouped before weighting so that equal totals tie across weeks.

## Records

The flag and override endpoints cannot set manual grades. Records are
keyed by GitLab login and task name. The server rejects a name used for
both a manual and a submission-based task across groups. Use fresh names
when changing task kinds to avoid reusing old records.

[Rendering](render.md) skips manual task directories. Keep student
records out of the deadlines files and the course repository.
