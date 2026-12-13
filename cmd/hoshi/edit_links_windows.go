package main

import (
	"os"

	"golang.org/x/sys/windows"
)

func editHasHardLinks(file *os.File, _ os.FileInfo) (bool, error) {
	var info windows.ByHandleFileInformation
	err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info)
	return info.NumberOfLinks > 1, err
}
