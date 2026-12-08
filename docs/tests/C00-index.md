# C00 - Test cases

**Purpose:** The test cases of each area, by test layer: unit tests,
fuzz targets, and conformance checks.

S11-verification-and-spikes says what each test layer is and what gates a
release. A page here lists the cases for one area, and the specs it
verifies name it in their `**Tests:**` line. Each page is
`docs/tests/C<NN>-<slug>.md`. Run `mise run doc:index` to list a new
one here.

Development stopped on 2026-12-08, before V1 shipped. The status column
was not maintained. Every page still says Draft, although many of
its cases exist as tests and fuzz targets. R14-retrospective records
what was built.

| ID | Description | Status |
|----|-------------|--------|
| C01-network-and-dns | Network and DNS | Draft |
| C02-streams-and-tls | Streams, TLS, and the Inspection CA | Draft |
| C03-policy-and-approvals | Policy and Approvals | Draft |
| C04-projects | Projects | Draft |
| C05-credentials-and-store | Credentials and the Secret Store | Draft |
| C06-model-api | Model API | Draft |
| C07-dependency-gate | Dependency Gate | Draft |
| C08-git | Git | Draft |
| C09-guest-and-sessions | Guest and Sessions | Draft |
| C10-terminal | Terminal | Draft |
| C11-host-daemons | Host Daemons, Audit, and Disks | Draft |
| C12-install-and-downloads | Install and Downloads | Draft |
