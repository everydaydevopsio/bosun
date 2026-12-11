# Bosun engineering value — Thursday decision model

The measured inputs are 148 confirmed local completions, 185 reported findings, and a stratified sample of 100 with 52 Claude-valid, one Claude-invalid, 12 uncertain and 35 unverifiable. No qualified population valid-finding count can be obtained by multiplying sample precision by 185: strata were selected deliberately and 47% of sampled claims are unresolved or unverifiable. Eight findings across six clean reviews are **Claude candidate misses**, not verified defects. Human adjudication has not occurred.

## Remediation evidence

The Wednesday report says a release-workflow claim was fixed between two exact reviewed revisions. A read-only diff instead shows the cited later revision **removed** both the run-ID tag-reuse logic and the explicit GoReleaser tag binding present at the earlier revision. This contradicts the report's description of both the earlier valid finding and the later invalid finding. No tested fix is established by that pair. A commit landing after a review would also need a test or delivery check and a direct finding-to-change link. The verified remediated-defect count is therefore **zero established, with the true count unknown**. This means cost per remediated defect and realized time saved cannot be calculated; zero established is not evidence of zero actual fixes. The three revision claims are prioritized for independent human recheck in restricted storage.

## Scenario worksheet, not measured ROI

Use `D` for human-verified, unique, subsequently fixed defects; `H` for hours a developer would have spent finding and diagnosing each without Bosun; `R` for minutes to read and triage a Bosun review; `F` for minutes to disposition each false positive; `M` for minutes of remediation beyond what would have been required without Bosun; and `C` for incremental CI/CD minutes. A transparent time balance is `D × H − (review_count × R + false_positives × F + D × M + C) / 60`. Multiply by an agreed loaded hourly rate only after Mark supplies one. Provider charges and infrastructure cost are separate cash terms, not engineering hours.

| Assumption | Conservative | Expected | Optimistic |
| --- | ---: | ---: | ---: |
| Avoided discovery/diagnosis per verified defect (`H`) | 0.5 h | 2 h | 4 h |
| Human reading and triage per completed review (`R`) | 10 min | 6 min | 3 min |
| False-positive disposition (`F`) | 20 min | 10 min | 5 min |
| Extra remediation overhead (`M`) | 30 min | 15 min | 5 min |

These inputs are hypotheses for Friday calibration, not measured engineer behavior. With 148 completed local reviews, review overhead alone would be 24.7, 14.8 or 7.4 hours respectively. The single Claude-invalid claim is not a verified false positive: revision inspection contradicts its rationale. Neither the 185 claims nor the 52 sample verdicts can stand in for `D`. No net time-saved or ROI point estimate is defensible today. Record actual adjudication time, fix commit, tests, engineer discovery-time estimate and incremental CI runs for each confirmed defect; deduplicate multiple findings of one defect.

For a **hypothetical ten verified fixes**, the equation gives −24.7, +2.7 and +31.8 engineering hours under the conservative, expected and optimistic columns, **before** false-positive disposition and extra CI/CD time. These are sensitivity examples, not observed savings. Under the expected assumptions, at least nine verified fixes would be needed merely to cover 14.8 review hours before those other costs; the current verified-fix count cannot meet that evidence gate.
