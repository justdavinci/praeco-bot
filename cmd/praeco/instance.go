package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Hold an OS-level exclusive lock for the whole connection lifetime. This
// also protects pair/groups from opening the same session while run is live.
func lockInstance(dir string) (*os.File,error) {
	f,err:=os.OpenFile(filepath.Join(dir,"praeco.lock"),os.O_CREATE|os.O_RDWR,0600)
	if err!=nil{return nil,err}
	if err=syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);err!=nil{
		_ = f.Close()
		return nil,fmt.Errorf("another Praeco process is using this data directory (stop it first): %w",err)
	}
	return f,nil
}
