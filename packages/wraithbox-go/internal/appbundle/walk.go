package appbundle

import (
	"debug/buildinfo"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

// Files are the files Walk finds under a root, by path relative to it,
// with slashes.
type Files struct {
	MachO    []string
	Profiles []string
	Links    []string
}

// Walk finds every Mach-O file, provisioning profile and symbolic link
// under root. It knows a Mach-O file by its magic number, not its name
// or place, so a program left out of the layout table can't slip past
// the check. It doesn't follow links. Any other file type, or a file it
// can't read, is an error: the check fails closed.
func Walk(root string) (Files, error) {
	var found Files
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch mode := d.Type(); {
		case mode&fs.ModeSymlink != 0:
			found.Links = append(found.Links, rel)
			return nil
		case mode.IsDir():
			return nil
		case !mode.IsRegular():
			return fmt.Errorf("%s is neither a file, a directory nor a link (%s)", rel, mode)
		}
		if d.Name() == ProfileName {
			found.Profiles = append(found.Profiles, rel)
		}
		isMachO, err := IsMachO(path)
		if isMachO {
			found.MachO = append(found.MachO, rel)
		}
		return err
	})
	return found, err
}

// The magic numbers of Mach-O files, thin and fat, 32- and 64-bit, in
// either byte order (mach-o/loader.h, mach-o/fat.h).
var machOMagic = []uint32{
	macho.Magic32, macho.Magic64, macho.MagicFat, magicFat64,
	0xcefaedfe, 0xcffaedfe, 0xbebafeca, 0xbfbafeca,
}

// magicFat64 is FAT_MAGIC_64, which debug/macho doesn't name.
const magicFat64 = 0xcafebabf

// IsMachO reports whether the file at path starts with a Mach-O magic
// number. A file shorter than one isn't a Mach-O file.
func IsMachO(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	var head [4]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return false, nil
		}
		return false, err
	}
	return slices.Contains(machOMagic, binary.BigEndian.Uint32(head[:])), nil
}

// The section the Swift build links the stamp into
// (WraithBoxVM/Version.swift).
const (
	stampSegment = "__TEXT"
	stampSection = "__wb_version"
)

// The marks of a test build with the test data root (S06-05-disks,
// "Test data root"). A Swift program built with the compile condition
// WB_TEST_DATA_ROOT has the marker section, and the needs-vm test links
// the root into the data section. A Go program built with the tag has
// the tag in its build information.
const (
	testBuildSection = "__wb_test_build"
	TestDataSection  = "__wb_test_data"
	TestDataRootTag  = "wbtestdataroot"
)

// Linked is what the build linked into a program.
type Linked struct {
	// Stamp is the build version, or "" when it has none. A stamp outside
	// the version form counts as none.
	Stamp string
	// GoMain is the import path of a Go program's main package, from its
	// build information, or "" for a program that isn't Go.
	GoMain string
	// TestBuild says why the program is a test build with the test data
	// root, or is "" for a program that isn't one (testBuild).
	TestBuild string
}

// ReadLinked reads the build version and, for a Go program, the main
// package linked into the thin Mach-O program at path. A Swift program
// has the version in its __wb_version section, as `mise run swift:build`
// links it. A Go program was linked with `-X <version.StampVar>=<version>`,
// which its build information records. A fat file is an error: the
// bundle is arm64 only (NFR04-host-platforms).
func ReadLinked(path string) (Linked, error) {
	f, err := macho.Open(path)
	if err != nil {
		return Linked{}, fmt.Errorf("%s is not a thin Mach-O file: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	var linked Linked
	section := f.Section(stampSection)
	hasSection := section != nil && section.Seg == stampSegment
	if hasSection {
		data, err := section.Data()
		if err != nil {
			return Linked{}, err
		}
		linked.Stamp = validOrNone(string(data))
	}
	// A program without the section and without Go build information has
	// no stamp: that is the answer, and the check refuses it.
	info, err := buildinfo.ReadFile(path)
	if err == nil {
		linked.GoMain = info.Path
		if !hasSection {
			linked.Stamp = validOrNone(goStamp(info))
		}
	} else {
		info = nil
	}
	linked.TestBuild = testBuild(sectionNames(f), info)
	return linked, nil
}

func sectionNames(f *macho.File) []string {
	names := make([]string, 0, len(f.Sections))
	for _, s := range f.Sections {
		names = append(names, s.Name)
	}
	return names
}

// testBuild says why a program with these section names and this Go
// build information, nil for a program that isn't Go, is a test build
// with the test data root. It returns "" for a program that isn't one.
// A section counts in any segment, so a program that moved it still
// fails the check (S17-01-bundle, "The entitlement check").
func testBuild(sections []string, info *buildinfo.BuildInfo) string {
	for _, name := range sections {
		if name == testBuildSection || name == TestDataSection {
			return "has the section " + name + " of a test build"
		}
	}
	if info == nil {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "-tags" && slices.Contains(strings.Split(s.Value, ","), TestDataRootTag) {
			return "is built with the tag " + TestDataRootTag
		}
	}
	return ""
}

// goStamp returns the value the build's -ldflags gave version.StampVar.
func goStamp(info *buildinfo.BuildInfo) string {
	for _, s := range info.Settings {
		if s.Key != "-ldflags" {
			continue
		}
		for field := range strings.FieldsSeq(s.Value) {
			if v, ok := strings.CutPrefix(field, version.StampVar+"="); ok {
				return v
			}
		}
	}
	return ""
}

func validOrNone(s string) string {
	if version.Valid(s) {
		return s
	}
	return ""
}
