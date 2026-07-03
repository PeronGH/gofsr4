//go:build windows

package main

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	registryClassRoot = `System\CurrentControlSet\Control\Class`
	regSubKeyUMD      = "UMD"
	regValueFsrDll    = "FsrOvrDLLPath"
	defaultFsrDLLName = "amdxcffx64.dll"
)

// status describes the current FSR override state for an adapter.
type status struct {
	Adapter        adapter
	CurrentDLL     string // resolved override path (empty = registry value not set)
	UsingDefault   bool   // current path points at the driver's default amdxcffx64.dll
	DefaultDLL     string // the driver's default FSR library
	CurrentVersion string // detected FSR version for CurrentDLL (or "" if unknown)
	DefaultVersion string // detected FSR version for DefaultDLL
}

// fsr4 wraps an ADL context and the adapter it operates on.
type fsr4 struct {
	adl *adl
	adapter
}

// newFSR4 opens ADL and selects an AMD adapter. When index < 0 the first
// accessible AMD adapter is used.
func newFSR4(index int) (*fsr4, error) {
	a, err := newADL()
	if err != nil {
		return nil, err
	}
	adapters, err := a.adapters()
	if err != nil {
		a.Close()
		return nil, err
	}
	if len(adapters) == 0 {
		a.Close()
		return nil, errors.New("no accessible AMD GPU found")
	}

	var sel adapter
	if index < 0 {
		sel = adapters[0]
	} else {
		for _, ad := range adapters {
			if int(ad.Index) == index {
				sel = ad
				break
			}
		}
		if sel.RegistryPath == "" {
			a.Close()
			return nil, fmt.Errorf("adapter index %d not found among %d AMD adapter(s)", index, len(adapters))
		}
	}
	return &fsr4{adl: a, adapter: sel}, nil
}

func (f *fsr4) close() { f.adl.Close() }

// defaultDLL resolves the driver's default amdxcffx64.dll path.
func (f *fsr4) defaultDLL() (string, error) {
	dir, err := f.adl.driverDirectory(f.Index)
	if err != nil {
		return "", err
	}
	// ADL2_Driver_Path_Get returns the driver directory with a trailing
	// separator (the reference C++ appends the file name directly).
	if dir == "" || (dir[len(dir)-1] != '\\' && dir[len(dir)-1] != '/') {
		dir += `\`
	}
	return dir + defaultFsrDLLName, nil
}

// currentDLL reads the override DLL currently stored in the driver registry.
// It returns "" with a nil error when the value is not set. Reads go directly
// to the registry because ADL2_Adapter_RegValueString_Get is unreliable
// across driver versions (older drivers store values as REG_BINARY, newer as
// REG_SZ/REG_DWORD) — mirroring the reference implementation.
func (f *fsr4) currentDLL() (string, error) {
	path := registryClassRoot + `\` + f.RegistryPath + `\` + regSubKeyUMD
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return "", nil // key/value absent means no override configured
	}
	defer key.Close()

	if val, _, err := key.GetStringValue(regValueFsrDll); err == nil {
		return val, nil
	}
	// Fallback: some drivers persist the path as REG_BINARY UTF-16.
	if raw, _, err := key.GetBinaryValue(regValueFsrDll); err == nil && len(raw) > 0 {
		return decodeUTF16(raw), nil
	}
	return "", nil
}

// setOverride writes the override DLL path through ADL.
func (f *fsr4) setOverride(dllPath string) error {
	return f.adl.setRegistryString(f.Index, regSubKeyUMD, regValueFsrDll, dllPath)
}

// status reports the current override state for the adapter.
func (f *fsr4) status() (*status, error) {
	defDLL, err := f.defaultDLL()
	if err != nil {
		return nil, err
	}
	cur, err := f.currentDLL()
	if err != nil {
		return nil, err
	}
	usingDefault := cur == "" || stringsEqualFold(cur, defDLL)

	s := &status{
		Adapter:      f.adapter,
		CurrentDLL:   cur,
		UsingDefault: usingDefault,
		DefaultDLL:   defDLL,
	}
	if cur != "" {
		if v, err := fileVersion(cur); err == nil {
			s.CurrentVersion = fsrLabel(v)
		} else {
			s.CurrentVersion = "unknown"
		}
	}
	if v, err := fileVersion(defDLL); err == nil {
		s.DefaultVersion = fsrLabel(v)
	} else {
		s.DefaultVersion = "unknown"
	}
	return s, nil
}

// enableOverride sets the override to the given amdxcffx64.dll path.
func (f *fsr4) enableOverride(dllPath string) error {
	if dllPath == "" {
		return errors.New("dll path is required")
	}
	return f.setOverride(dllPath)
}

// disableOverride resets the override to the driver's default FSR library.
func (f *fsr4) disableOverride() error {
	defDLL, err := f.defaultDLL()
	if err != nil {
		return err
	}
	return f.setOverride(defDLL)
}

// fileVersion reads the VS_FIXEDFILEINFO version string (e.g. "1.0.0.39849")
// from a PE file's version resource.
func fileVersion(path string) (string, error) {
	var zero windows.Handle
	size, err := windows.GetFileVersionInfoSize(path, &zero)
	if err != nil {
		return "", fmt.Errorf("GetFileVersionInfoSize: %w", err)
	}
	if size == 0 {
		return "", errors.New("no version resource")
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return "", fmt.Errorf("GetFileVersionInfo: %w", err)
	}
	var ffi *windows.VS_FIXEDFILEINFO
	ffiLen := uint32(unsafe.Sizeof(windows.VS_FIXEDFILEINFO{}))
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, (unsafe.Pointer)(&ffi), &ffiLen); err != nil {
		return "", fmt.Errorf("VerQueryValue: %w", err)
	}
	if ffi == nil {
		return "", errors.New("VerQueryValue returned no fixed info")
	}
	return fmt.Sprintf("%d.%d.%d.%d",
		(ffi.FileVersionMS>>16)&0xFFFF,
		(ffi.FileVersionMS>>0)&0xFFFF,
		(ffi.FileVersionLS>>16)&0xFFFF,
		(ffi.FileVersionLS>>0)&0xFFFF,
	), nil
}

// fsrLabel maps an amdxcffx64.dll file version to a friendly FSR version, as
// observed in shipping AMD driver packages.
func fsrLabel(version string) string {
	switch version {
	case "1.0.0.38222", "1.0.0.38733", "1.0.0.39037":
		return "FSR 4.0.0 Preview"
	case "1.0.0.39849":
		return "FSR 4.0.0"
	case "1.0.0.40394":
		return "FSR 4.0.1"
	case "1.0.2.44374":
		return "FSR 4.0.2"
	case "2.1.0.551":
		return "FSR 4.0.3"
	case "2.1.0.968", "2.2.0.1328", "2.2.0.0":
		return "FSR 4.1.0"
	case "2.3.0.2740", "2.3.0.2913", "2.3.0.0":
		return "FSR 4.1.1"
	default:
		return "FSR ?"
	}
}

// decodeUTF16 decodes a little-endian UTF-16 byte slice to a string, trimming
// trailing NULs.
func decodeUTF16(b []byte) string {
	if len(b)%2 != 0 {
		b = b[:len(b)-1]
	}
	u16 := make([]uint16, len(b)/2)
	for i := range u16 {
		u16[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	s := windows.UTF16ToString(u16)
	return s
}

// stringsEqualFold compares two paths case-insensitively.
func stringsEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 32
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 32
		}
		if ca != cb {
			return false
		}
	}
	return true
}
