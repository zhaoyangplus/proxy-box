package core

import "runtime"

const releaseBase = "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.34/"

type archiveKind int

const (
	archiveZip archiveKind = iota
	archiveGz
)

type exeFormat int

const (
	formatPE exeFormat = iota
	formatMachO
	formatELF
)

type coreAsset struct {
	Name     string
	SHA256   string
	Size     int64
	Archive  archiveKind
	FileName string
	Format   exeFormat
	Arch     string
}

// Sizes and digests are the GitHub release asset metadata for MetaCubeX/mihomo v1.19.34 on 2026-11-30.
var coreAssets = map[string]coreAsset{
	"windows/amd64": {
		Name:     "mihomo-windows-amd64-compatible-v1.19.34.zip",
		SHA256:   "cd6738d4648cc1a5f48049a1343b697ab510889d648f045c5c780fc1ab443a79",
		Size:     22417383,
		Archive:  archiveZip,
		FileName: "mihomo.exe",
		Format:   formatPE,
		Arch:     "amd64",
	},
	"windows/arm64": {
		Name:     "mihomo-windows-arm64-v1.19.34.zip",
		SHA256:   "076cb04a21377675bcf009b8d1dd83006ce2464aa537e37bce1faf6d3504f554",
		Size:     20065674,
		Archive:  archiveZip,
		FileName: "mihomo.exe",
		Format:   formatPE,
		Arch:     "arm64",
	},
	"darwin/amd64": {
		Name:     "mihomo-darwin-amd64-compatible-v1.19.34.gz",
		SHA256:   "703bceaa494732fa456f47e6ac2f06bf0bc5593d4c927d5f61e10f1a31039c37",
		Size:     22213898,
		Archive:  archiveGz,
		FileName: "mihomo",
		Format:   formatMachO,
		Arch:     "amd64",
	},
	"darwin/arm64": {
		Name:     "mihomo-darwin-arm64-v1.19.34.gz",
		SHA256:   "1a7a20eca63fbbaec90137717465bfde488d0db2a3a79b8fadebf9b2545b6e4c",
		Size:     20649699,
		Archive:  archiveGz,
		FileName: "mihomo",
		Format:   formatMachO,
		Arch:     "arm64",
	},
	"linux/amd64": {
		Name:     "mihomo-linux-amd64-compatible-v1.19.34.gz",
		SHA256:   "2763f5b414527f7baf6dc57e3f82f3ab561eedf34bfd7c2f2cde1f7e592efe06",
		Size:     22766457,
		Archive:  archiveGz,
		FileName: "mihomo",
		Format:   formatELF,
		Arch:     "amd64",
	},
	"linux/arm64": {
		Name:     "mihomo-linux-arm64-v1.19.34.gz",
		SHA256:   "daaf78a6240a282cdfd75bcbf98fe321f6bd52765cc29e79f344191198f0b50f",
		Size:     20684679,
		Archive:  archiveGz,
		FileName: "mihomo",
		Format:   formatELF,
		Arch:     "arm64",
	},
}

// AssetSpec describes one official MetaCubeX/mihomo release asset.
type AssetSpec struct {
	GOOS     string
	GOARCH   string
	Name     string
	URL      string
	SHA256   string
	Size     int64
	Archive  string
	FileName string
}

// LookupAsset returns the official mihomo asset metadata for goos/goarch.
func LookupAsset(goos, goarch string) (AssetSpec, bool) {
	a, ok := lookupCoreAsset(goos, goarch)
	if !ok {
		return AssetSpec{}, false
	}
	archive := "zip"
	if a.Archive == archiveGz {
		archive = "gz"
	}
	return AssetSpec{
		GOOS:     goos,
		GOARCH:   goarch,
		Name:     a.Name,
		URL:      releaseBase + a.Name,
		SHA256:   a.SHA256,
		Size:     a.Size,
		Archive:  archive,
		FileName: a.FileName,
	}, true
}

func lookupCoreAsset(goos, goarch string) (coreAsset, bool) {
	a, ok := coreAssets[goos+"/"+goarch]
	return a, ok
}

var currentCore, haveCore = lookupCoreAsset(runtime.GOOS, runtime.GOARCH)

var (
	AssetName      = currentCore.Name
	AssetSHA256    = currentCore.SHA256
	AssetSize      = currentCore.Size
	AssetURL       = releaseBase + currentCore.Name
	BinaryFileName = currentCore.FileName
)
