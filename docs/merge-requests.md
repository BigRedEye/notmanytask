# Merge request workflow

Enabled by the `gitlab.mergeRequests` block in the config; without it the
server scores pipelines on `submits/<task>` branches as before.

## Flow

1. A student's repository is a fork of `gitlab.templateProject` into the
   course group. The student pushes a solution to `submits/<task>`.
2. Within `pullIntervals.mergeRequests` the robot opens a merge request from
   that branch into `targetBranch`. CI runs on it, reviewers leave threads.
3. When the request is quiet (last pipeline and last review thread older
   than `reviewTtl`), green, mergeable, has no unresolved threads and only
   touches `tasks/<task>/`, the robot merges it. `reviewTtl: 0` keeps
   requests tracked and scored but never merges.
4. A merged request scores like a successful pipeline submitted at its last
   pipeline time, through the deadline policy of the group.

## Re-checks

Merged requests keep being synced. To re-check a task with new tests, run a
pipeline on every `submits/<task>` branch (the merged head): a red result
takes the credit away and the task shows as failed. A push past the merged
head gets a new merge request, which goes through the same flow; the earliest
green merged request of the task wins, so a later merge never lowers a score.

## Task status

| merge request | status | score |
|---|---|---|
| merged, last pipeline green | `success` | by pipeline time |
| merged, last pipeline not green (re-check) | `failed` | 0 |
| open, last pipeline failed | `failed` | 0 |
| open, touches files outside `tasks/<task>/` | `failed` | 0 |
| open, empty diff (the solution was pushed to `main` directly) | `failed` | 0 |
| open, gitlab says conflict | `failed` | 0 |
| open, unresolved review threads | `review_unresolved` | 0 |
| open, threads resolved, waiting | `review_resolved` | 0 |
| open, green, waiting for the review period | `review_pending` | 0 |
| closed | `review_pending` | 0 |
| no merge request | `assigned` | 0 |

The highest applicable row in the table determines the status. Among merged
requests, the earliest successful pipeline counts. A review mark is shown
when any request of the task has notes or was merged by a person.

## Task kinds

In both deadlines formats, tasks default to `kind: regular`. For regular
tasks a flag takes precedence over a pipeline or merge request. For
`kind: crashme`, only a flag earns credit. A score override takes precedence
in both cases.

In v2, [manual tasks](grading.md) use teacher records and require
`scoring.maxMark`. Only these tasks support `default: pending` or `default: auto`.

### Upgrading existing courses

The server and `nmt render` reject unknown and duplicate YAML keys in both
v1 and v2. Replace `crashme: true` with `kind: crashme` and remove
`crashme: false`. In the standings API, task definitions now expose the
string `Kind` (`regular` or `crashme`) in place of the boolean `Crashme`.

For a live course, first deploy a server that accepts both spellings.
Validate the new deadlines with the strict CLI, publish them and check
that flag-only tasks still require flags. Then deploy the strict server.
Use the same intermediate version for rollback. Older servers that only
recognize `crashme: true` silently treat `kind: crashme` as regular.
