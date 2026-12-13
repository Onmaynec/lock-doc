package main

import (
	"reflect"
	"testing"
)

func TestReleaseSelfTest(t *testing.T) {
	r,err:=runSelfTest()
	if err!=nil || r.Error!="" || r.Version!=version || !reflect.DeepEqual(r.Passed,[]string{"scan","crc32","conflicts","isolation","verified-rollback"}) {
		t.Fatalf("%+v %v",r,err)
	}
}
