# Clarity eval: 20261228-152838

33 cases (14 labeled, 19 human with 3860 words; 19 train, 14 test), 5 reps, 1 arms, 165 rows, 0 errors.

## Arms

| arm | model | temp | effort | rows | err | retried | recall | false alarms per 1000 words | dropped | p50 ms | p95 ms | in tok | out tok | think tok | cost | cost per call |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| haiku55 | anthropic/claude-haiku-5.5 | default | default | 165 | 0 | 1 | 17% | 1.5 | 2% | 2707 | 4450 | 1972 | 519 | 439 | $0.075 | $0.00046 |

Recall: share of labeled spots that a finding's quote overlaps, over every rep.
False alarms: findings per 1000 words on the human cases, whose right answer is few or
none. Dropped: share of findings whose quote is not in the passage, which the judge
throws away. Retried: rows that took more than one HTTP call. Latency: the final HTTP
call only. Tokens: mean per row, summed over every HTTP call the row made. Cost: recorded
token usage at the model's list price. A finding on a labeled case that overlaps no
label counts neither way, since only the sure spots have a label. Rows that produced no
answer are in errors.jsonl and never in these numbers.

## Labeled spots, found in reps

| case | kind | quote | haiku55 |
|---|---|---|---|
| ai-architecture-scheduler | name_change | the node | 0/5 |
| ai-cli-readme-intro | figure_of_speech | flow between machines like the tide: gently, predictably | 5/5 |
| ai-cli-readme-intro | figure_of_speech | people who live in the terminal | 2/5 |
| ai-code-review-reply | figure_of_speech | more machinery | 0/5 |
| ai-design-overview | name_change | original assets | 0/5 |
| ai-help-article | name_change | other members | 0/5 |
| ai-library-concepts | name_change | computationally expensive operations | 0/5 |
| ai-library-concepts | name_change | distinct thresholds | 0/5 |
| ai-mailing-list-reply | figure_of_speech | common culprits | 0/5 |
| ai-mailing-list-reply | figure_of_speech | hits the filesystem hard | 3/5 |
| ai-meeting-notes | figure_of_speech | the 1.31 jump | 0/5 |
| ai-meeting-notes | figure_of_speech | the two worst offenders | 0/5 |
| ai-onboarding-paragraph | figure_of_speech | hit the staging APIs | 0/5 |
| ai-postmortem-section | name_change | client services | 0/5 |
| ai-pr-description | name_change | failing endpoints | 0/5 |
| ai-security-advisory | name_change | session identifiers | 0/5 |
| ai-support-reply | name_change | scheduled dispatches | 0/5 |
| ai-support-reply | name_change | these daily insights | 0/5 |
| ai-terse-engineer | figure_of_speech | Deploys were crawling today | 0/5 |
| ai-terse-engineer | figure_of_speech | it won't move under us | 4/5 |
| ai-terse-engineer | figure_of_speech | we paid for both at once | 4/5 |

## Findings on the human cases, reported in reps

| case | kind | quote | haiku55 |
|---|---|---|---|
| hard-human-bold-list-readme | figure_of_speech | cutting-edge transmissions | 1/5 |
| hard-human-bold-list-readme | figure_of_speech | for cutting-edge transmissions | 4/5 |
| hard-human-bold-list-readme | figure_of_speech | will cheer you up | 1/5 |
| human-blog-docker-janitor | figure_of_speech | will start to eat up disk space | 1/5 |
| human-blog-qa-testing | figure_of_speech | kills inovation | 1/5 |
| human-blog-qa-testing | figure_of_speech | step outside the boundaries of the test plan | 1/5 |
| human-blog-qa-testing | figure_of_speech | will no longer hold up | 2/5 |
| human-django-performance-tradeoffs | figure_of_speech | memory-hungry that the system starts | 1/5 |
| human-go-commit-copyn | figure_of_speech | does not change a ton | 3/5 |
| human-go-commit-copyn | figure_of_speech | drift out of sync | 1/5 |
| human-go-commit-copyn | figure_of_speech | give up a small amount of the win | 2/5 |
| human-go-commit-copyn | figure_of_speech | give up a small amount of the win of 60630 | 1/5 |
| human-go-commit-copyn | figure_of_speech | this CL does not change a ton | 2/5 |
| human-go-commit-copyn | name_change | deletes the forked copy of copy | 1/5 |
| human-go-commit-copyn | name_change | forked copy of copy | 1/5 |
| human-go-contributors-summit-compiler | figure_of_speech | splitting the user base | 1/5 |
| human-go-preemption-alternatives | figure_of_speech | thoroughly bamboozles | 1/5 |
| human-go-preemption-alternatives | figure_of_speech | thoroughly bamboozles debuggers | 2/5 |
| human-ripgrep-why-not | figure_of_speech | every feature under the sun | 1/5 |
| human-ripgrep-why-not | figure_of_speech | under the sun | 1/5 |

