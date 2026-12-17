# x/distro errors

<!-- Generated from the registered errors by TestErrorsFile in types/errors_file_test.go. Do not edit:
     go test ./types -run TestErrorsFile -update-errors -->

Every error the module registers, in the codespace `distro`, with its code, its exact text and the gRPC status a query
failing with it carries. A failed transaction's result carries the codespace and the code; its log carries the text,
after what the module adds. A code missing from the list is retired and is never reused (see `types/errors.go`).

| Code | Error | Text | gRPC status |
|---:|---|---|---|
| 1100 | `ErrUnauthorized` | unauthorized | Unknown |
| 1101 | `ErrInvalidParams` | invalid params | Unknown |
| 1103 | `ErrInvalidDate` | invalid date | Unknown |
| 1104 | `ErrInvalidAddress` | invalid address | Unknown |
| 1105 | `ErrInvalidConfig` | invalid config | Unknown |
| 1106 | `ErrAlreadyTrusted` | already a trusted member | Unknown |
| 1107 | `ErrNotTrusted` | not a trusted member | Unknown |
| 1108 | `ErrUnknownDistributionType` | unknown distribution type | NotFound |
| 1109 | `ErrInvalidTypeConfig` | invalid type config | Unknown |
| 1110 | `ErrUnknownRewardType` | reward type not in the algorithm's list for the distribution type | Unknown |
| 1115 | `ErrWrongAlgorithm` | algorithm is not the one the network's code gives for the date | Unknown |
| 1118 | `ErrUnsupportedFormatVersion` | unsupported tree format version | Unknown |
| 1119 | `ErrInvalidLimitRule` | invalid limit rule | Unknown |
| 1120 | `ErrInvalidEmissionSettings` | invalid emission settings | Unknown |
| 1121 | `ErrAllocationExceeded` | allocation exceeded | Unknown |
| 1122 | `ErrDistributionNotFound` | distribution not found | NotFound |
| 1123 | `ErrDistributionNotVoting` | distribution is not open for voting | Unknown |
| 1124 | `ErrDistributionApproved` | distribution already approved | Unknown |
| 1125 | `ErrNotVotingAgent` | not an active voting agent | Unknown |
| 1126 | `ErrNodeNotActive` | node is not active | Unknown |
| 1127 | `ErrNodeNotOwned` | node is not activated under the operator | Unknown |
| 1128 | `ErrAgentAlreadyAuthorized` | agent already authorized | Unknown |
| 1129 | `ErrTooManyVotingAgents` | too many voting agents | Unknown |
| 1130 | `ErrVotingAgentNotFound` | voting agent not found | NotFound |
| 1131 | `ErrNotVotingAgentOperator` | voting agent belongs to another operator | Unknown |
| 1132 | `ErrVotingAgentChangeLimit` | daily voting agent change limit reached | Unknown |
| 1133 | `ErrWrongRound` | wrong round | Unknown |
| 1134 | `ErrDuplicateVote` | duplicate vote | Unknown |
| 1135 | `ErrVoteLimitReached` | vote limit reached | Unknown |
| 1136 | `ErrInvalidImplementation` | invalid implementation | Unknown |
| 1137 | `ErrInvalidSummaryProof` | invalid summary proof | Unknown |
| 1138 | `ErrRootMismatch` | root mismatch | Unknown |
| 1139 | `ErrSummaryTotalsMismatch` | reward-type totals do not add up to the reward total | Unknown |
| 1140 | `ErrInvalidVoteLimit` | invalid vote limit | Unknown |
| 1141 | `ErrMemoNotAllowed` | memo not allowed | Unknown |
| 1142 | `ErrRewardDenomMismatch` | reward denomination does not match the chain's | Unknown |
| 1143 | `ErrNotChallengeable` | distribution cannot be challenged | Unknown |
| 1144 | `ErrChallengeNotUnderReview` | challenge not under review | Unknown |
| 1145 | `ErrSlashDestinationUnavailable` | slash destination unavailable | Unknown |
| 1146 | `ErrInsufficientBond` | insufficient bond | Unknown |
| 1147 | `ErrInvalidChallenge` | invalid challenge | Unknown |
| 1148 | `ErrInvalidEvidence` | invalid evidence | Unknown |
| 1149 | `ErrNotChallenger` | signer is not the challenger | Unknown |
| 1150 | `ErrTooManyEvidenceAdditions` | too many evidence additions | Unknown |
| 1151 | `ErrChallengeNotFound` | challenge not found | NotFound |
| 1152 | `ErrChallengeNotOpen` | challenge not open | Unknown |
| 1153 | `ErrChallengeResolved` | challenge already resolved | Unknown |
| 1154 | `ErrAlreadySupported` | challenge already supported | Unknown |
| 1155 | `ErrNoVotingWeight` | no voting weight | Unknown |
| 1156 | `ErrInvalidSlashFraction` | invalid slash fraction | Unknown |
| 1158 | `ErrInvalidDuration` | invalid duration | Unknown |
| 1159 | `ErrAlreadyPaused` | already paused | Unknown |
| 1160 | `ErrNotPaused` | not paused | Unknown |
| 1161 | `ErrInvalidResumeDate` | invalid resume date | Unknown |
| 1162 | `ErrDistributionPaused` | distribution paused | Unknown |
| 1163 | `ErrNotStale` | distribution not stale | Unknown |
| 1164 | `ErrDistributionFinalized` | distribution finalized | Unknown |
| 1165 | `ErrClaimsPaid` | claims already paid | Unknown |
| 1166 | `ErrDistributionNotFinalized` | distribution not finalized | Unknown |
| 1168 | `ErrIndexOutOfRange` | index out of range | Unknown |
| 1170 | `ErrInvalidAttributes` | invalid attributes | Unknown |
| 1171 | `ErrInvalidProof` | invalid proof | Unknown |
| 1173 | `ErrClaimExceedsTotal` | claim exceeds the committed total | Unknown |
| 1175 | `ErrTooManyClaims` | too many claims | Unknown |
| 1176 | `ErrFeeExemptClaimForOthers` | claims for other recipients must pay a fee | Unknown |
| 1177 | `ErrClaimQuotaExceeded` | daily self-claim quota exceeded | Unknown |
| 1178 | `ErrWalletAlreadyOnHold` | wallet already on hold | Unknown |
| 1179 | `ErrWalletHoldNotFound` | wallet hold not found | NotFound |
| 1180 | `ErrTooManyWallets` | too many wallets | Unknown |
| 1181 | `ErrInvalidVote` | invalid vote | Unknown |
| 1182 | `ErrInvalidSeededSnapshot` | invalid seeded snapshot | Unknown |
| 1183 | `ErrRecordMismatch` | record mismatch | Unknown |
| 1184 | `ErrApprovedRootMismatch` | subtree roots do not join to the approved root | Unknown |
| 1185 | `ErrInvalidReason` | invalid reason | Unknown |
| 1186 | `ErrInvalidText` | invalid text | Unknown |
| 1187 | `ErrChallengesOpen` | challenges still open | Unknown |
| 1188 | `ErrDuplicateClaim` | two claim items for the same leaf | Unknown |
| 1189 | `ErrMinterUnavailable` | module account cannot mint | Unknown |
| 1190 | `ErrInvalidSnapshotCorrection` | invalid snapshot correction | Unknown |
| 1191 | `ErrUnsupportedAlgorithm` | algorithm not supported by the running code: it does not define it, or its limit rules do not cover it | Unknown |
| 1192 | `ErrLimitUnavailable` | limits unavailable | Unknown |
| 1193 | `ErrMintExceedsFinalized` | minted total would exceed the finalized total | Unknown |
| 1194 | `ErrMintExceedsSchedule` | minted total would exceed the schedule's emission | Unknown |
| 1195 | `ErrSupplyExceedsSchedule` | supply would exceed the schedule's total | Unknown |
| 1196 | `ErrWrongFormatVersion` | tree format version is not the date's version | Unknown |
| 1197 | `ErrClaimIneligible` | claim ineligible | Unknown |
| 1198 | `ErrClaimAlreadyPaid` | claim already paid | Unknown |
| 1199 | `ErrAlgorithmNotFound` | algorithm not found | NotFound |
| 1200 | `ErrNoClaims` | claim has no items | Unknown |
| 1201 | `ErrInvalidSkipReason` | invalid skip reason | Unknown |
| 1202 | `ErrMaxSupplyExceeded` | supply would exceed the maximum supply | Unknown |
| 1203 | `ErrNoWallets` | no wallets | Unknown |
| 1204 | `ErrDuplicateWallet` | wallet listed twice | Unknown |
| 1205 | `ErrChallengeBondNotSet` | challenge bond not set | Unknown |
| 1206 | `ErrChallengePeriodNotExtendable` | challenge period cannot be extended | Unknown |
| 1207 | `ErrInvalidAmount` | invalid amount | Unknown |
