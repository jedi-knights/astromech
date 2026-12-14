package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxConfigFiles caps how many files loadDir reads from one directory, so a
// directory pointed at by mistake (or filled by a runaway process) can't
// make startup or a reload unbounded.
const maxConfigFiles = 1000

// loadDir loads every *.yaml / *.yml file directly in dir, in file-name
// order, the way cron reads /etc/cron.d. Subdirectories and dotfiles are
// skipped.
//
// Each file may set its own timezone, which becomes the default for that
// file's jobs. The daemon settings (service, http_addr, stop_wait) may be
// set in at most one file, since two files disagreeing about them would be
// ambiguous. Job names must be unique across all files.
func loadDir(dir string) (*Config, error) {
	entries, err := os.ReadDir(dir) // Sorted by file name.
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		if e.IsDir() || strings.HasPrefix(name, ".") || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		files = append(files, name)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("config: %s: no *.yaml or *.yml files", dir)
	}
	if len(files) > maxConfigFiles {
		return nil, fmt.Errorf("config: %s: %d config files, more than the limit of %d", dir, len(files), maxConfigFiles)
	}

	merged := &Config{}
	settingFile := map[string]string{} // daemon setting → file that set it
	jobFile := map[string]string{}     // job name → file that defined it
	claim := func(setting string, isSet bool, file string) error {
		if !isSet {
			return nil
		}
		if prev, ok := settingFile[setting]; ok {
			return fmt.Errorf("config: %s is set in both %s and %s; set daemon settings in one file", setting, prev, file)
		}
		settingFile[setting] = file
		return nil
	}

	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return nil, fmt.Errorf("config: read %s: %w", file, err)
		}
		var c Config
		if err := yaml.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("config: %s: parse yaml: %w", file, err)
		}
		for _, s := range []struct {
			name  string
			isSet bool
		}{{"service", c.Service != ""}, {"http_addr", c.HTTPAddr != ""}, {"stop_wait", c.StopWait != 0}} {
			if err := claim(s.name, s.isSet, file); err != nil {
				return nil, err
			}
		}
		if c.Service != "" {
			merged.Service = c.Service
		}
		if c.HTTPAddr != "" {
			merged.HTTPAddr = c.HTTPAddr
		}
		if c.StopWait != 0 {
			merged.StopWait = c.StopWait
		}
		for _, j := range c.Jobs {
			if j.Timezone == "" {
				j.Timezone = c.Timezone
			}
			if prev, ok := jobFile[j.Name]; ok && j.Name != "" {
				return nil, fmt.Errorf("config: duplicate job name %q in %s and %s", j.Name, prev, file)
			}
			jobFile[j.Name] = file
			merged.Jobs = append(merged.Jobs, j)
		}
	}

	if err := merged.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	return merged, nil
}
