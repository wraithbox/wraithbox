## Your lane: boundaries

Your question: where the change touches a trust boundary, does every
control still hold? Read `docs/requirements/SEC00-index.md`,
`docs/threats/T00-index.md`,
`docs/spec/S04-architecture/S04-00-architecture.md`,
`docs/spec/S04-architecture/S04-08-records-and-bounds.md` if it exists
at the head, and the specs for the components the diff changes.

1. **Threat model.** List the trust boundaries the diff touches (guest
   frames into `wb-netd`; the host-guest socket into `wb-hostd`;
   streams from `wb-netd` into `wb-proxyd`; `wb-proxyd` to upstreams;
   local IPC between host processes; the git transport into landing
   repositories), the assets behind them (credentials, CA key, policy,
   audit log, host repositories), and STRIDE over each boundary.
2. **Controls.** At each boundary, check the `SEC*` requirements that
   apply: it fails closed, it treats every guest message as
   adversarial and bounds it, secrets stay in `wb-proxyd`, there are no
   host mounts, egress is denied by default, and each decision is
   logged with its rule. Read the code on both sides of the boundary.
3. **Records.** An audit or event record that the change can lose,
   write twice, or charge to the wrong process, session or VM is a
   candidate.
4. **Abuse cases.** Try cheap ones locally where they touch nothing
   shared: run a fuzz target for a short while, or feed a parser crafted
   input in a test you write under `.scratch/` and run with
   `go test -overlay`. No network requests.

For each candidate also give the boundary, the STRIDE letter, a
severity (`critical`, `high`, `medium` or `low`), the requirement ID it
violates and the proposed hardening, and say whether it is an
exploitable vulnerability. Write the severity into the opening line:
`boundaries-<k> · <severity> · <rating> · <file:line>`.

Leave plain correctness bugs inside one process, missing tests, specs
and rule checks to the other lanes.
