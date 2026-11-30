package core

import (
	"encoding/binary"
	"io"
	"os"
)

func binaryHeaderOK(path string) bool {
	if !haveCore {
		return false
	}
	data, err := readBinaryPrefix(path)
	if err != nil {
		return false
	}
	return payloadMatches(currentCore, data)
}

func payloadMatches(a coreAsset, data []byte) bool {
	switch a.Format {
	case formatPE:
		return peMatches(data, a.Arch)
	case formatMachO:
		return machoMatches(data, a.Arch)
	case formatELF:
		return elfMatches(data, a.Arch)
	default:
		return false
	}
}

func readBinaryPrefix(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	n := st.Size()
	if n <= 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if n > 1<<20 {
		n = 1 << 20
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(f, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func peMatches(data []byte, arch string) bool {
	if len(data) < 2 || data[0] != 'M' || data[1] != 'Z' {
		return false
	}
	if len(data) < 0x40 {
		return true
	}
	off := int(binary.LittleEndian.Uint32(data[0x3C:0x40]))
	if off < 0x40 || off > len(data)-6 {
		return true
	}
	if data[off] != 'P' || data[off+1] != 'E' || data[off+2] != 0 || data[off+3] != 0 {
		return false
	}
	machine := binary.LittleEndian.Uint16(data[off+4 : off+6])
	switch arch {
	case "amd64":
		return machine == 0x8664
	case "arm64":
		return machine == 0xAA64
	default:
		return false
	}
}

const (
	cpuTypeAMD64 = 0x01000007
	cpuTypeARM64 = 0x0100000c
)

func machoMatches(data []byte, arch string) bool {
	if len(data) < 4 {
		return false
	}
	want, ok := machCPU(arch)
	if !ok {
		return false
	}
	le := binary.LittleEndian.Uint32(data[:4])
	switch le {
	case 0xFEEDFACE, 0xFEEDFACF:
		if len(data) < 8 {
			return true
		}
		return binary.LittleEndian.Uint32(data[4:8]) == want
	}
	be := binary.BigEndian.Uint32(data[:4])
	switch be {
	case 0xCAFEBABE:
		return fatHasCPU(data, want, binary.BigEndian)
	case 0xBEBAFECA:
		return fatHasCPU(data, want, binary.LittleEndian)
	default:
		return false
	}
}

func machCPU(arch string) (uint32, bool) {
	switch arch {
	case "amd64":
		return cpuTypeAMD64, true
	case "arm64":
		return cpuTypeARM64, true
	default:
		return 0, false
	}
}

func fatHasCPU(data []byte, want uint32, order binary.ByteOrder) bool {
	if len(data) < 8 {
		return true
	}
	n := order.Uint32(data[4:8])
	if n == 0 || n > 16 {
		return false
	}
	off := 8
	sawAll := true
	for i := uint32(0); i < n; i++ {
		if off+4 > len(data) {
			sawAll = false
			break
		}
		if order.Uint32(data[off:off+4]) == want {
			return true
		}
		off += 20
	}
	if !sawAll && len(data) < 28 {
		return true
	}
	return false
}

func elfMatches(data []byte, arch string) bool {
	if len(data) < 4 || data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
		return false
	}
	if len(data) < 20 {
		return true
	}
	order := binary.ByteOrder(binary.LittleEndian)
	if data[5] == 2 {
		order = binary.BigEndian
	}
	machine := order.Uint16(data[18:20])
	switch arch {
	case "amd64":
		return machine == 0x3e
	case "arm64":
		return machine == 0xb7
	default:
		return false
	}
}
