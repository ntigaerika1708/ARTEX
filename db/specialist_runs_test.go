package db

import "testing"

func TestAddImportedFinding_PendingDecepticonSource(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	tk, err := d.CreateTask("imported finding", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer d.DeleteTask(tk.ID)

	id, err := d.AddImportedFinding(tk.ID, "specialist", "Missing security header", "low", "X-Frame-Options absent", "login response", FindingSourceDecepticon, FindingSourceDecepticon)
	if err != nil {
		t.Fatal(err)
	}
	var status, source, verification string
	if err := d.QueryRow(`SELECT status, source, verification_status FROM findings WHERE id=$1`, id).Scan(&status, &source, &verification); err != nil {
		t.Fatal(err)
	}
	if status != FindingPending || source != FindingSourceDecepticon || verification != VerificationUnverified {
		t.Fatalf("status=%s source=%s verification=%s", status, source, verification)
	}

	run, err := d.CreateSpecialistRun(tk.ID, SpecialistEngineDecepticon, "artex-lab")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != SpecialistStatusStarting {
		t.Fatalf("created status = %s", run.Status)
	}
	active, err := d.ActiveSpecialistRun(tk.ID)
	if err != nil || active == nil || active.ID != run.ID {
		t.Fatalf("active run = %+v, %v", active, err)
	}
}
