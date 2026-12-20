//go:build linux

package main

import "testing"

func TestGatewayGate(t *testing.T) {
	for _, name := range []string{"known", "unknown", "overspend", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			b := allowance{Limit: limits{Calls: 2, BodyBytes: 2000, OutputTokens: 700}}
			slot := charge{Task: nonce(), Request: nonce(), Kind: "investigate", BodyHash: digest([]byte("example")), Bytes: 800}
			must(t, b.hold(slot))
			next := slot
			next.Request = nonce()
			next.Task = nonce()
			next.Kind = "repair"
			usage := receipt{digest([]byte("response")), 150, 100}
			switch name {
			case "known":
				must(t, b.record(slot.Request, usage))
				must(t, b.hold(next))
				expect(t, b.Unknown == 1 && b.KnownInput == 150 && b.KnownOutput == 100 && b.Left() == (limits{0, 400, 88}))
			case "unknown":
				expect(t, b.hold(next) != nil && b.Unknown == 1 && len(b.Requests) == 1)
			case "overspend":
				must(t, b.record(slot.Request, usage))
				next.Bytes = 1201
				expect(t, b.hold(next) != nil && b.Left() == (limits{1, 1200, 600}))
			case "duplicate":
				must(t, b.record(slot.Request, usage))
				expect(t, b.hold(slot) != nil && b.record(slot.Request, usage) != nil)
				must(t, b.hold(next))
				expect(t, b.record(next.Request, usage) != nil && b.Unknown == 1)
			}
		})
	}
}

// Freeze the exact legacy request from the public continuation before changing dispatch.
func TestGatewayHistoricalRequest(t *testing.T) {
	files := publicSample()
	a := readAction{Name: "read_file", File: 1, Start: 1, Count: 4}
	i := investigation{Goal: trialGoal, PublicTrial: true, Inputs: trialInputs(), Calls: 1, History: []finding{{Action: a, LastLine: 4}}}
	in, e := i.context(files)
	must(t, e)
	body, e := (deepSeek{}).prepare(in)
	must(t, e)
	expect(t, digest(body) == "ed27f9e2c7069fedc7a63be10c5e5c744f4aac2e40f111fb0c28e41edf4b2ec4")
}
