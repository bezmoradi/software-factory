package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	rulesetFile   = ".github/rulesets/main.json"
	workflowFiles = ".github/workflows/*.y*ml"
	mainBranch    = "main"
)

type job struct {
	Name     string    `yaml:"name"`
	If       string    `yaml:"if"`
	Uses     string    `yaml:"uses"`
	Strategy yaml.Node `yaml:"strategy"`
}

type workflow struct {
	On   yaml.Node      `yaml:"on"`
	Jobs map[string]job `yaml:"jobs"`
}

type filters struct {
	Types          []string  `yaml:"types"`
	Branches       []string  `yaml:"branches"`
	BranchesIgnore yaml.Node `yaml:"branches-ignore"`
	Paths          yaml.Node `yaml:"paths"`
	PathsIgnore    yaml.Node `yaml:"paths-ignore"`
}

type ruleset struct {
	Rules []struct {
		Type       string `json:"type"`
		Parameters struct {
			Checks []struct {
				Context string `json:"context"`
			} `json:"required_status_checks"`
		} `json:"parameters"`
	} `json:"rules"`
}

func main() {
	problems, count, err := compare()
	if err != nil {
		fmt.Fprintln(os.Stderr, "checkrequired:", err)
		os.Exit(2)
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Println(p)
		}
		fmt.Printf("Required checks: %d problem(s).\n", len(problems))
		os.Exit(1)
	}
	fmt.Printf("Required checks: the %d checks that pull requests report and the ones %s requires agree.\n", count, rulesetFile)
}

func compare() (problems []string, count int, err error) {
	required, err := requiredChecks()
	if err != nil {
		return nil, 0, err
	}
	files, err := filepath.Glob(workflowFiles)
	if err != nil {
		return nil, 0, err
	}
	if len(files) == 0 {
		return nil, 0, fmt.Errorf("no file matches %s; run it from the repository's root", workflowFiles)
	}
	reportedBy := map[string]string{}
	for _, file := range files {
		found, err := readWorkflow(file, required, reportedBy)
		if err != nil {
			return nil, 0, fmt.Errorf("%s: %w", file, err)
		}
		problems = append(problems, found...)
	}
	for _, name := range required {
		if reportedBy[name] == "" {
			problems = append(problems, fmt.Sprintf("%s: %q is required, but no job that runs on pull requests has that name, so every pull request would wait for it forever.", rulesetFile, name))
		}
	}
	return problems, len(reportedBy), nil
}

func requiredChecks() ([]string, error) {
	data, err := os.ReadFile(rulesetFile)
	if err != nil {
		return nil, err
	}
	var rules ruleset
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("%s: %w", rulesetFile, err)
	}
	var names []string
	for _, rule := range rules.Rules {
		if rule.Type != "required_status_checks" {
			continue
		}
		for _, check := range rule.Parameters.Checks {
			names = append(names, check.Context)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%s requires no check", rulesetFile)
	}
	return names, nil
}

func readWorkflow(file string, required []string, reportedBy map[string]string) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var w workflow
	if err := yaml.Unmarshal(data, &w); err != nil {
		return nil, err
	}
	runs, filter, err := onPullRequests(&w.On)
	if err != nil || !runs {
		return nil, err
	}
	if len(w.Jobs) == 0 {
		return nil, errors.New("it has no jobs")
	}
	ids := make([]string, 0, len(w.Jobs))
	for id := range w.Jobs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, file+": "+fmt.Sprintf(format, args...))
	}
	for _, id := range ids {
		j := w.Jobs[id]
		name := j.Name
		if name == "" {
			name = id
		}
		if what := unknownName(j); what != "" {
			add("%q has %s, so its check's name can't be known. Write one job for each check.", name, what)
			continue
		}
		if other := reportedBy[name]; other != "" {
			add("%q has the same name as a job in %s, so one could pass for the other. Give each its own name.", name, other)
			continue
		}
		reportedBy[name] = file
		if j.If != "" && !alwaysRuns(j.If) {
			add("%q can be skipped by its if, and GitHub counts a skipped check as passed. Remove the if.", name)
		}
		if filter != "" {
			add("%q doesn't run on every pull request, because of its workflow's %s filter, and one without it would wait for it forever. Remove the filter.", name, filter)
		}
		if !slices.Contains(required, name) {
			add("%q runs on pull requests but isn't required, so a pull request can merge while it fails. Add it to %s.", name, rulesetFile)
		}
	}
	return problems, nil
}

func unknownName(j job) string {
	switch {
	case j.Uses != "":
		return "a reusable workflow"
	case !j.Strategy.IsZero():
		return "a strategy"
	case strings.Contains(j.Name, "${{"):
		return "an expression in its name"
	}
	return ""
}

func alwaysRuns(condition string) bool {
	condition = strings.TrimSpace(condition)
	if inner, found := strings.CutPrefix(condition, "${{"); found {
		condition = strings.TrimSpace(strings.TrimSuffix(inner, "}}"))
	}
	return condition == "always()"
}

func onPullRequests(on *yaml.Node) (runs bool, filter string, err error) {
	events := map[string]yaml.Node{}
	switch on.Kind {
	case yaml.ScalarNode:
		events[on.Value] = yaml.Node{}
	case yaml.SequenceNode:
		var names []string
		if err := on.Decode(&names); err != nil {
			return false, "", err
		}
		for _, name := range names {
			events[name] = yaml.Node{}
		}
	case yaml.MappingNode:
		if err := on.Decode(&events); err != nil {
			return false, "", err
		}
	default:
		return false, "", errors.New("its on names no event")
	}
	for _, event := range []string{"pull_request", "pull_request_target"} {
		node, found := events[event]
		if !found {
			continue
		}
		runs = true
		if node.IsZero() {
			continue
		}
		var f filters
		if err := node.Decode(&f); err != nil {
			return false, "", fmt.Errorf("%s: %w", event, err)
		}
		if name := f.skips(); name != "" {
			filter = name
		}
	}
	return runs, filter, nil
}

func (f filters) skips() string {
	switch {
	case !f.Paths.IsZero():
		return "paths"
	case !f.PathsIgnore.IsZero():
		return "paths-ignore"
	case !f.BranchesIgnore.IsZero():
		return "branches-ignore"
	case f.Branches != nil && !slices.Equal(f.Branches, []string{mainBranch}):
		return "branches"
	}
	for _, needed := range []string{"opened", "synchronize", "reopened"} {
		if f.Types != nil && !slices.Contains(f.Types, needed) {
			return "types"
		}
	}
	return ""
}
