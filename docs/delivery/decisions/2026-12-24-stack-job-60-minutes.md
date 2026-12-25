## 2026-12-24: The CI `stack` job may take 60 minutes on GitHub's runners (TICK-1538)
- **Decided by:** the Technical Lead.
- **What:** the limit goes from 50 to 60 minutes. Slow machines add about 8 minutes, and the job timed out twice on PR #1437 with no failed test.
- **Revisit when:** the job goes over 60 minutes. Then cut time from it, starting with the image build; don't raise the limit again. Owner then: the Quality, Testing & CI Advisor.
- **Dissent:** none.
