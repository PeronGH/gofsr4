# gofsr4

A small Windows CLI to manage the global AMD **FSR 4 (ML Redstone)** DLL override —
the same setting RadeonTuner exposes under "FSR Override Library". It drives the
AMD Display Library (`atiadlxx.dll`) directly, so no Radeon Software install is
required (works with the "Driver Only" install type).

## What it does

The FSR 4 override is the driver registry value `UMD\FsrOvrDLLPath`, which tells
the AMD driver to load a specific `amdxcffx64.dll` (the FSR model library)
instead of its bundled default. gofsr4 writes that value **through ADL**
(`ADL2_Adapter_RegValueString_Set`) — i.e. via the driver rather than by
hand-editing the registry — and reads it back directly from
`HKLM\System\CurrentControlSet\Control\Class\<gpu>\UMD` (ADL's string getter is
unreliable across driver versions). The override takes effect for games launched
afterwards; a running game (or the driver) may need to be restarted.

## Usage

```
gofsr4 status
gofsr4 enable <path-to-amdxcffx64.dll>
gofsr4 disable
gofsr4 -adapter 0 status
```

- `status`   — show the active and default FSR library paths and detected versions.
- `enable`   — set the override to the given DLL.
- `disable`  — reset the override to the driver's default `amdxcffx64.dll`.

`-adapter <index>` selects a specific AMD adapter; the default is the first
accessible one.

Reading/writing `HKLM` driver settings requires running as **administrator**.

## Building

```
go build
# or cross-compile from another OS:
GOOS=windows GOARCH=amd64 go build -o gofsr4.exe
```

## Requirements

- Windows 10 64-bit or higher
- AMD Radeon driver (driver-only install is fine), RDNA or newer
- Run as administrator

## Limitations

- Global override only (the per-app `FfxDllPath` profile path is not implemented).
- The FSR version table is built from observed shipping driver DLL versions and
  will need extending as new FSR releases ship.
- The ADL context is backed by the process's ucrt allocator so ADL's internal
  frees match; the program is a short-lived CLI.
