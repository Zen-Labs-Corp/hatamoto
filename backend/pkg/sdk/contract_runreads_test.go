package sdk

import (
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"
)

// TestContractRunReads pins the run store reads surface (SDK 0.32).
func TestContractRunReads(t *testing.T) {
	var m Manifest
	in := `{"runs":[{"name":"r","cron":"tick","standing_approval":{"fields":["price"],"schemas":["product"],"read_store":true}}]}`
	if err := jsonv2.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	if sa := m.Runs[0].StandingApproval; sa == nil || !sa.ReadStore {
		t.Fatalf("StandingApproval = %+v, want ReadStore", sa)
	}
}

func readStoreManifest(sdkRange string) Manifest {
	r := validRun()
	r.Cron, r.StandingApproval = "tick", validStanding()
	r.StandingApproval.ReadStore = true
	return Manifest{Name: "wp", Version: "1.0.0", SDK: sdkRange,
		Cron: []CronJob{{Name: "tick", Every: "1h"}}, Runs: []Run{r}}
}

func TestReadStoreValid(t *testing.T) {
	m := readStoreManifest("^0.32")
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestReadStoreNeedsSDK032(t *testing.T) {
	for _, rng := range []string{"^0.31", ">=0.5"} {
		m := readStoreManifest(rng)
		if err := m.Validate(); err == nil || !strings.Contains(err.Error(), `declare "sdk": "^0.32"`) {
			t.Errorf("sdk %q: %v", rng, err)
		}
	}
}

func TestReadStoreNeedsCron(t *testing.T) {
	m := readStoreManifest("^0.32")
	m.Runs[0].Cron = ""
	if err := m.Validate(); err == nil {
		t.Fatal("read_store on a run without cron was accepted")
	}
}

func TestStrayReadStoreIsIgnored(t *testing.T) {
	var m Manifest
	if err := jsonv2.Unmarshal([]byte(`{"runs":[{"name":"r","read_store":true}],"read_store":true}`), &m); err != nil {
		t.Fatal(err)
	}
	if m.Runs[0].StandingApproval != nil {
		t.Fatalf("a stray read_store set %+v", m.Runs[0].StandingApproval)
	}
}

func TestStandingWithoutReadStoreMarshalsUnchanged(t *testing.T) {
	b, err := jsonv2.Marshal(validStanding())
	if err != nil || string(b) != `{"fields":["price"],"schemas":["product"]}` {
		t.Fatalf("got %s, %v", b, err)
	}
}
