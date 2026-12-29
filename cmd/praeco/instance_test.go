package main

import "testing"

func TestInstanceLock(t *testing.T){
	dir:=t.TempDir()
	f,err:=lockInstance(dir);if err!=nil{t.Fatal(err)}
	if duplicate,err:=lockInstance(dir);err==nil{duplicate.Close();f.Close();t.Fatal("second instance acquired the same session lock")}
	if err=f.Close();err!=nil{t.Fatal(err)}
	f,err=lockInstance(dir);if err!=nil{t.Fatal(err)}
	f.Close()
}
