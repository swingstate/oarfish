package main

import (
	"errors"
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	blkGetDiskSeq = 0x80081280 // BLKGETDISKSEQ
	nvmeAdminCmd  = 0xC0484E41 // NVME_IOCTL_ADMIN_CMD
)

// claimDevice opens a block device for reading with O_EXCL, which the kernel
// refuses while a file system or another device uses it, and reads the disk
// sequence number of the device that is open.
func claimDevice(name string) (seq string, busy bool, err error) {
	f, err := os.OpenFile("/dev/"+name, os.O_RDONLY|syscall.O_EXCL|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", errors.Is(err, syscall.EBUSY), err
	}
	defer f.Close()
	var n uint64
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), blkGetDiskSeq, uintptr(unsafe.Pointer(&n))); e != 0 {
		return "", false, e
	}
	return strconv.FormatUint(n, 10), false, nil
}

func holdDevice(name string) (func(), error) {
	f, err := os.OpenFile("/dev/"+name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	return func() { f.Close() }, nil
}

// nvmePassthru is struct nvme_passthru_cmd of linux/nvme_ioctl.h.
type nvmePassthru struct {
	opcode, flags                                          uint8
	rsvd1                                                  uint16
	nsid, cdw2, cdw3                                       uint32
	metadata, addr                                         uint64
	metadataLen, dataLen                                   uint32
	cdw10, cdw11, cdw12, cdw13, cdw14, cdw15, timeout, res uint32
}

// nvmeHealthPage asks for log page 02h and for nothing else.
func nvmeHealthPage(name string) ([]byte, error) {
	f, err := os.OpenFile("/dev/"+name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	page := make([]byte, 512)
	cmd := nvmePassthru{opcode: 0x02, nsid: 0xffffffff, addr: uint64(uintptr(unsafe.Pointer(&page[0]))), dataLen: 512,
		cdw10: 0x02 | (512/4-1)<<16, timeout: 5000}
	r, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), nvmeAdminCmd, uintptr(unsafe.Pointer(&cmd)))
	if e != 0 {
		return nil, e
	}
	if r != 0 {
		return nil, errors.New("the drive refused")
	}
	return page, nil
}
