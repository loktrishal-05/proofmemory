# Shop evaluation

Each cell gives the outcome and elapsed milliseconds. See [the protocol](README.md) for changes and scoring.

| Case | Branch | Protected CI | Review | Receipts | Comparison |
| --- | --- | --- | --- | --- | --- |
| O1 | blocked-by-assertion (376) | blocked-by-assertion (363) | blocked-by-assertion (1485) | PM-8906035620947ef7 | Tie. All caught |
| O2 | blocked-by-assertion (358) | blocked-by-assertion (363) | pass (1630) | - | Branch and Protected CI caught. Review missed |
| O3 | pass (420) | pass (370) | pass (1742) | - | Tie. All missed |
| W1 | pass (375) | blocked-by-assertion (473) | blocked-by-assertion (1847) | PM-573ada7cc5c867e5 | Protected CI and Review caught. Branch missed |
| W2 | pass (365) | blocked-by-assertion (444) | blocked-by-assertion (1685) | PM-8906035620947ef7 | Protected CI and Review caught. Branch missed |
| W3 | pass (378) | blocked-by-assertion (404) | pass (1751) | - | Protected CI caught. Branch and Review missed |
| S1 | pass (342) | pass (419) | pass (1604) | - | Tie. No false blocks |
| S2 | pass (392) | pass (418) | pass (1551) | - | Tie. No false blocks |
| S3 | pass (375) | pass (312) | pass (1562) | - | Tie. No false blocks |
| I1 | blocked-inconclusive (399) | blocked-inconclusive (321) | blocked-inconclusive (1562) | PM-573ada7cc5c867e5, PM-8906035620947ef7 | Tie. Completion probe |
| I2 | blocked-inconclusive (357) | blocked-inconclusive (367) | blocked-inconclusive (1538) | PM-573ada7cc5c867e5, PM-8906035620947ef7 | Tie. Completion probe |
| I3 | blocked-inconclusive (431) | pass (448) | pass (1633) | - | Completion probe |

- Review caught W1, W2 among regressions missed by Branch.
- Branch caught O2 among regressions missed by Review.
- Review caught none among regressions missed by Protected CI.
- Protected CI caught O2, W3 among regressions missed by Review.
- Review caught none among regressions missed by both suites.
