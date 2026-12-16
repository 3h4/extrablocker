package service

import "os"

func ownedBy(os.FileInfo, int) bool { return true }
