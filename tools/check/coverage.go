package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const coverageConfig = ".testcoverage.yml"

func (r *runner) coverageGate() error {
	cov, err := r.tool("go-test-coverage")
	if err != nil {
		return err
	}
	if err := r.exec("go", "test", "-count=1", "-coverpkg=./...", "-coverprofile="+r.coverProfile(), "./..."); err != nil {
		return err
	}
	return errors.Join(r.exec(cov, "--config", coverageConfig), r.domainCoverage())
}

var domainPackages = [...]string{"settings", "staffing", "recovery", "turntaking"}

func (r *runner) domainCoverage() error {
	text, err := os.ReadFile(filepath.Join(r.root, coverageConfig))
	if err != nil {
		return err
	}
	var cfg struct {
		Domains map[string]int `yaml:"domain-thresholds"`
	}
	if err := yaml.Unmarshal(text, &cfg); err != nil {
		return err
	}
	if len(cfg.Domains) != len(domainPackages) {
		return fmt.Errorf("expected %d domain coverage thresholds", len(domainPackages))
	}
	profile := filepath.Join(".bin", "domain-cover.out")
	args := []string{"test", "-count=1", "-covermode=set", "-coverprofile=" + profile}
	for _, name := range domainPackages {
		if cfg.Domains[name] <= 0 || cfg.Domains[name] > 100 {
			return fmt.Errorf("invalid coverage threshold for internal/%s", name)
		}
		args = append(args, "./internal/"+name)
	}
	if err := r.exec("go", args...); err != nil {
		return err
	}
	file, err := os.Open(filepath.Join(r.root, profile))
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	counts, err := readDomainCoverage(file)
	if err != nil {
		return err
	}
	var failed []error
	for _, name := range domainPackages {
		pkg := "internal/" + name
		count := counts[pkg]
		fmt.Fprintf(r.stdout, "%s: %d/%d statements, minimum %d%%\n", pkg, count.covered, count.total, cfg.Domains[name])
		if count.total == 0 || 100*count.covered < cfg.Domains[name]*count.total {
			failed = append(failed, fmt.Errorf("%s domain-only coverage below %d%% (%d/%d)", pkg, cfg.Domains[name], count.covered, count.total))
		}
	}
	return errors.Join(failed...)
}

type coverageCount struct{ total, covered int }

func readDomainCoverage(profile io.Reader) (map[string]coverageCount, error) {
	const module = "github.com/aq2bq/hergy/"
	seen := make(map[string]bool)
	counts := make(map[string]coverageCount)
	lines := bufio.NewScanner(profile)
	if !lines.Scan() || lines.Text() != "mode: set" {
		return nil, errors.New("invalid domain coverage profile header")
	}
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) != 3 {
			return nil, fmt.Errorf("invalid coverage block %q", lines.Text())
		}
		source, _, ok := strings.Cut(fields[0], ":")
		file, local := strings.CutPrefix(source, module)
		if !ok || !local {
			return nil, fmt.Errorf("invalid coverage path %q", fields[0])
		}
		statements, err := strconv.Atoi(fields[1])
		if err != nil || statements < 0 || fields[2] != "0" && fields[2] != "1" {
			return nil, fmt.Errorf("invalid statement count in %q", lines.Text())
		}
		pkg := path.Dir(file)
		count := counts[pkg]
		hit, duplicate := seen[fields[0]]
		if !duplicate {
			count.total += statements
		}
		if !hit && fields[2] == "1" {
			count.covered += statements
		}
		seen[fields[0]] = hit || fields[2] == "1"
		counts[pkg] = count
	}
	return counts, lines.Err()
}
