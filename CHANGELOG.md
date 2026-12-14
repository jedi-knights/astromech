# Changelog

## 0.6.3 (2026-12-14)

### Bug Fixes

- **homebrew:** shorten the formula description to pass brew style (#32) (08b473c)

## 0.6.2 (2026-12-14)

### Bug Fixes

- **homebrew:** replace post_install with a mkdir caveat (#31) (6dca7f5)

## 0.6.1 (2026-12-14)

### Bug Fixes

- **homebrew:** let service jobs find docker in /usr/local/bin (#30) (36fdd9a)

## 0.6.0 (2026-12-14)

### Features

- **homebrew:** run astromech with brew services (#29) (ab262a4)

## 0.5.1 (2026-12-14)

### Bug Fixes

- **cmd:** honor OTEL_TRACES_EXPORTER=none to stop printing job spans (#28) (e3d9bab)

## 0.5.0 (2026-12-14)

### Features

- **cmd:** reload the config on change or SIGHUP (#24) (b997012)

## 0.4.0 (2026-12-14)

### Features

- **cmd:** add astromech convert for classic crontabs (#23) (5305498)

## 0.3.0 (2026-12-14)

### Features

- support @reboot as run once at daemon start (#22) (c68e0af)
- **config:** load every config file in a directory (#21) (547c42a)

## 0.2.4 (2026-12-14)

### Bug Fixes

- **cmd:** log what each job prints (#20) (1c60afa)

## 0.2.3 (2026-12-14)

### Bug Fixes

- **cmd:** report the module version for go install builds (#19) (244f13f)

## 0.2.2 (2026-12-14)

### Bug Fixes

- **cron:** stop Next hanging on DST changes and follow Vixie rules (#18) (368e571)

## 0.2.1 (2026-12-14)

### Performance Improvements

- **cron:** sort entries without allocating on each wake (#17) (e0351f6)

## 0.2.0 (2026-12-14)

### Features

- publish binaries and a homebrew formula via goreleaser (#9) (be2f64d)

## 0.1.0 (2026-12-14)

### Features

- scaffold astromech scheduler (af5f856)

### Bug Fixes

- **cron:** stop Next skipping the minute boundary (#2) (1b80e44)
- **config:** honour http_addr from the config file (#3) (5061796)
