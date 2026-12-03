// Package guestadmin holds the in-guest check of the guest admin
// password's rotation: the enable, reset and disable that wb-guestd
// runs as root at first contact (S15-04-guest-admin, "One password per
// VM"; C09-guest-and-sessions, "The guest admin password";
// SEC11-root-gains-nothing; SEC04-no-guest-secrets).
//
// The check is a test behind the build tag `conformance`, so `go test
// ./...` and CI never run it. `mise run conformance:build` compiles it
// for darwin/arm64 into .build/conformance/guestadmin.test, and it is
// run by hand as root in a test guest that `mise run vm:provision`
// made, whose SSH user holds the volume's only secure token, as
// wbadmin does in a product image (S11-verification-and-spikes,
// "Conformance suite"). It skips, saying why, when it doesn't run in a
// guest, doesn't run as root, or WB_CONFORMANCE_ADMIN_USER doesn't name
// the user it may rotate. It reads that user's password from the first
// line of its standard input, rotates the password twice to new random
// ones that nothing keeps, and leaves the user disabled, so the guest
// is a throwaway one: neither SSH nor sudo works for that user
// afterwards.
package guestadmin
