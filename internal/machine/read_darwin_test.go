package machine

import "testing"

func TestParseDarwin(t *testing.T) {
	if a, b := parseLoad("{ 2.43 3.13 3.61 }\n"); a != 2.43 || b != 3.13 {
		t.Fatalf("load %v %v", a, b)
	}
	vm := "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free:      100.\nPages active:    999.\nPages inactive:  200.\nPages speculative:  50.\nPages purgeable: 70.\n"
	if got := parseVMStat(vm); got != 350*16384 {
		t.Fatalf("available %d", got)
	}
	ac := "Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t100%; charged; 0:00 remaining present: true\n"
	if b := parseBattery(ac); b == nil || b.OnBattery || b.Percent != 100 {
		t.Fatalf("battery %+v", b)
	}
	batt := "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t41%; discharging; 3:10 remaining present: true\n"
	if b := parseBattery(batt); b == nil || !b.OnBattery || b.Percent != 41 {
		t.Fatalf("battery %+v", b)
	}
	if b := parseBattery("Now drawing from 'AC Power'\n"); b != nil {
		t.Fatalf("a desktop has a battery: %+v", b)
	}
}
