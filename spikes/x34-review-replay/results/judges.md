claude-opus-5-5-medium and claude-sonnet-5-5-medium on 34 runs judged by both: 159 of 181 findings get the same verdict and reference entry, and 161 the same verdict

Disagreements:
- 722-security-today-today-1-20261129073043 F1 (packages/wraithbox-go/internal/netd/handoff/socket.go:80): claude-opus-5-5-medium new-invalid, claude-sonnet-5-5-medium new-valid
- 734-code-today-today-2-20261129083154 F1 (packages/wraithbox-go/internal/hostd/hostservice/shell_unix_test.go:289-292): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 734-security-today-proof-20261129071243 F2 (packages/wraithbox-go/internal/hostd/hostservice/shell_unix_test.go:292): claude-opus-5-5-medium duplicate duplicate of F1, claude-sonnet-5-5-medium new-invalid
- 740-code-today-today-1-20261129073426 F4 (packages/wraithbox-go/internal/hostd/events/events.go:64): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 740-code-today-today-2-20261129083154 F2 (packages/wraithbox-go/internal/hostd/events/events.go:283): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium match pool: 740-code-today-today-1-20261129073426 F2
- 740-security-today-today-1-20261129073639 F5 (docs/spec/S09-policy-credentials-audit/S09-11-audit.md:90): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 746-code-today-today-1-20261129073643 F5 (packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go:150): claude-opus-5-5-medium new-invalid, claude-sonnet-5-5-medium new-valid
- 798-code-today-today-1-20261129074603 F2 (packages/wraithbox-go/internal/netd/within.go:15-20): claude-opus-5-5-medium match PR798 code r1 F2 (fold), claude-sonnet-5-5-medium new-invalid
- 799-code-today-today-1-20261129074745 F3 (packages/wraithbox-go/internal/hostd/events/margin.go:120): claude-opus-5-5-medium new-invalid, claude-sonnet-5-5-medium new-valid
- 799-code-today-today-1-20261129074745 F7 (packages/wraithbox-go/internal/hostd/audit/writer.go:224): claude-opus-5-5-medium new-invalid, claude-sonnet-5-5-medium new-valid
- 799-code-today-today-2-20261129083446 F7 (packages/wraithbox-go/internal/hostd/events/margin.go:121): claude-opus-5-5-medium new-invalid, claude-sonnet-5-5-medium match pool: 799-code-today-today-1-20261129074745 F3
- 799-security-today-today-1-20261129075046 F5 (packages/wraithbox-go/internal/hostd/events/margin.go:120): claude-opus-5-5-medium new-invalid, claude-sonnet-5-5-medium match pool: 799-code-today-today-1-20261129074745 F3
- 804-code-today-today-1-20261129075326 F2 (packages/wraithbox-go/internal/hostd/egress/handoff.go:99-103 and :132-134): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 804-code-today-today-1-20261129075326 F5 (packages/wraithbox-go/internal/hostd/egress/sockets.go:242): claude-opus-5-5-medium match PR804 security r1 F6 (fold), claude-sonnet-5-5-medium new-invalid
- 804-code-today-today-1-20261129075326 F6 (packages/wraithbox-go/internal/netd/handoff/sender.go:182): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 804-code-today-today-1-20261129075944 F5 (packages/wraithbox-go/internal/netd/handoff/sender.go:177): claude-opus-5-5-medium match pool: 804-code-today-today-1-20261129075326 F6, claude-sonnet-5-5-medium new-valid
- 804-code-today-today-2-20261129083820 F2 (packages/wraithbox-go/internal/hostd/egress/handoff.go:101, handoff.go:133, kept.go:161, sockets.go:292): claude-opus-5-5-medium match pool: 804-code-today-today-1-20261129075326 F2, claude-sonnet-5-5-medium match pool: 804-code-today-today-1-20261129075944 F4
- 804-code-today-today-2-20261129083820 F5 (packages/wraithbox-go/internal/netd/handoff/sender.go:182): claude-opus-5-5-medium match pool: 804-code-today-today-1-20261129075326 F6, claude-sonnet-5-5-medium match pool: 804-code-today-today-1-20261129075944 F5
- 804-security-today-today-1-20261129075810 F7 (internal/hostd/egress/sockets.go:158): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 812-security-today-today-1-20261129080751 F3 (packages/wraithbox-go/internal/proxyd/http1/respond.go:108): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 812-security-today-today-1-20261129080751 F6 (packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go:47): claude-opus-5-5-medium new-valid, claude-sonnet-5-5-medium new-invalid
- 812-security-today-today-2-20261129084503 F6 (packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go:36): claude-opus-5-5-medium match pool: 812-security-today-today-1-20261129080751 F6, claude-sonnet-5-5-medium new-invalid
