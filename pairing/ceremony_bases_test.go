package pairing

import (
	"reflect"
	"testing"
)

func TestBuildBasesPrefersExplicitThenDetectedThenLoopback(t *testing.T) {
	got := buildBases(46405,
		[]string{" 8.215.75.6 ", "", "10.0.0.9"},
		[]string{"10.0.0.9", "192.168.1.20"},
	)
	want := []string{
		"http://8.215.75.6:46405",
		"http://10.0.0.9:46405",
		"http://192.168.1.20:46405",
		"http://localhost:46405",
		"http://127.0.0.1:46405",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildBases() = %v, want %v", got, want)
	}
}

func TestBuildBasesWithoutOverrides(t *testing.T) {
	got := buildBases(46405, []string{""}, nil)
	want := []string{"http://localhost:46405", "http://127.0.0.1:46405"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildBases() = %v, want %v", got, want)
	}
}
