package content_retention

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

const (
	ConfigOption          = "content_retention.config"
	EnabledOption         = "content_retention.enabled"
	RulesOption           = "content_retention.rules"
	MaxResponseMBOption   = "content_retention.max_response_mb"
	RetentionDaysOption   = "content_retention.days"
	DefaultMaxResponseMB  = 32
	DefaultRetentionDays  = 30
	MaxRules              = 1000
	MaxGroupsPerRule      = 100
	MaxGroupNameLength    = 128
	MaxResponseLimitMB    = 512
	MaxRetentionDaysLimit = 3650
)

const RetentionDirectoryEnv = "CONTENT_RETENTION_DIR"
const MaxResponseMBEnv = "CONTENT_RETENTION_MAX_RESPONSE_MB"
const RetentionDaysEnv = "CONTENT_RETENTION_DAYS"

type Rule struct {
	UserID int      `json:"user_id"`
	Groups []string `json:"groups"`
}

type Config struct {
	Enabled       bool   `json:"enabled"`
	Rules         []Rule `json:"rules"`
	MaxResponseMB int    `json:"max_response_mb"`
	RetentionDays int    `json:"retention_days"`
}

type publishedConfig struct {
	config       Config
	groupsByUser map[int]map[string]struct{}
	expiryReady  bool
}

// UserPolicy is an immutable view of one user's rules at a point in time.
type UserPolicy struct {
	groups           map[string]struct{}
	MaxResponseBytes int
}

var configValue atomic.Value
var environmentDefaults = sync.OnceValues(readEnvironment)

func init() {
	publish(Config{MaxResponseMB: DefaultMaxResponseMB, RetentionDays: DefaultRetentionDays}, false)
}

func readEnvironment() (Config, error) {
	rules := []Rule(nil)
	if raw := strings.TrimSpace(os.Getenv("CONTENT_RETENTION_RULES")); raw != "" {
		parsed, err := ValidateRulesJSON(raw)
		if err != nil {
			parsed, err = parseLegacyRules(raw)
		}
		if err != nil {
			return Config{}, errors.New("invalid CONTENT_RETENTION_RULES")
		}
		rules = parsed
	}
	maxResponseMB := common.GetEnvOrDefault(MaxResponseMBEnv, DefaultMaxResponseMB)
	if maxResponseMB < 1 || maxResponseMB > MaxResponseLimitMB {
		maxResponseMB = DefaultMaxResponseMB
	}
	retentionDays := DefaultRetentionDays
	if raw := strings.TrimSpace(os.Getenv(RetentionDaysEnv)); raw != "" {
		var err error
		retentionDays, err = strconv.Atoi(raw)
		if err != nil || retentionDays < 1 || retentionDays > MaxRetentionDaysLimit {
			return Config{}, errors.New("invalid CONTENT_RETENTION_DAYS")
		}
	}
	return Config{
		Enabled:       len(rules) > 0,
		Rules:         rules,
		MaxResponseMB: maxResponseMB,
		RetentionDays: retentionDays,
	}, nil
}

func parseLegacyRules(raw string) ([]Rule, error) {
	byUser := make(map[int][]string)
	for item := range strings.SplitSeq(raw, ",") {
		userText, group, ok := strings.Cut(strings.TrimSpace(item), ":")
		if !ok {
			return nil, errors.New("legacy retention rules must use user_id:group entries")
		}
		userID, err := strconv.Atoi(strings.TrimSpace(userText))
		if err != nil || userID <= 0 || strings.TrimSpace(group) == "" {
			return nil, errors.New("legacy retention rule is invalid")
		}
		byUser[userID] = append(byUser[userID], strings.TrimSpace(group))
	}
	rules := make([]Rule, 0, len(byUser))
	for userID, groups := range byUser {
		rules = append(rules, Rule{UserID: userID, Groups: groups})
	}
	encoded, err := common.Marshal(rules)
	if err != nil {
		return nil, err
	}
	return ValidateRulesJSON(string(encoded))
}

func Current() Config {
	return configValue.Load().(publishedConfig).config.clone()
}

func (c Config) clone() Config {
	c.Rules = append([]Rule{}, c.Rules...)
	for i := range c.Rules {
		c.Rules[i].Groups = slices.Clone(c.Rules[i].Groups)
	}
	return c
}

func Publish(config Config) {
	publish(config, true)
}

func SuspendInvalidConfig() {
	config := Current()
	config.Enabled = false
	publish(config, false)
}

func ExpiryDays() (int, bool) {
	current := configValue.Load().(publishedConfig)
	return current.config.RetentionDays, current.expiryReady
}

func publish(config Config, expiryReady bool) {
	published := publishedConfig{config: config.clone(), expiryReady: expiryReady}
	if config.Enabled {
		published.groupsByUser = make(map[int]map[string]struct{}, len(config.Rules))
		for _, rule := range published.config.Rules {
			groups := published.groupsByUser[rule.UserID]
			if groups == nil {
				groups = make(map[string]struct{}, len(rule.Groups))
				published.groupsByUser[rule.UserID] = groups
			}
			for _, group := range rule.Groups {
				groups[group] = struct{}{}
			}
		}
	}
	configValue.Store(published)
}

func IsConfigOption(key string) bool {
	switch key {
	case ConfigOption, EnabledOption, RulesOption, MaxResponseMBOption, RetentionDaysOption:
		return true
	default:
		return false
	}
}

func FromOptions(values map[string]string) (Config, error) {
	if raw, exists := values[ConfigOption]; exists {
		var config Config
		if err := common.UnmarshalJsonStr(raw, &config); err != nil {
			return Config{}, err
		}
		return ValidateConfig(config)
	}
	defaults, err := environmentDefaults()
	if err != nil {
		return Config{}, err
	}
	config := defaults.clone()
	for key, value := range values {
		if err := config.applyLegacyOption(key, value); err != nil {
			return Config{}, err
		}
	}
	return config, nil
}

func ValidateConfig(config Config) (Config, error) {
	rules, err := normalizeRules(config.clone().Rules)
	if err != nil {
		return Config{}, err
	}
	config.Rules = rules
	if config.Enabled && len(rules) == 0 {
		return Config{}, errors.New("No retention rules configured")
	}
	for key, value := range map[string]int{MaxResponseMBOption: config.MaxResponseMB, RetentionDaysOption: config.RetentionDays} {
		if err := ValidateOption(key, strconv.Itoa(value)); err != nil {
			return Config{}, err
		}
	}
	return config, nil
}

func Directory() string {
	path := strings.TrimSpace(os.Getenv(RetentionDirectoryEnv))
	if path == "" {
		path = "/data/content-retention"
	}
	return filepath.Clean(path)
}

func PolicyForUser(userID int) UserPolicy {
	published := configValue.Load().(publishedConfig)
	return UserPolicy{
		groups:           published.groupsByUser[userID],
		MaxResponseBytes: published.config.MaxResponseMB << 20,
	}
}

func (p UserPolicy) HasRules() bool {
	return len(p.groups) > 0
}

func (p UserPolicy) Allows(group string) bool {
	if group == "" {
		return false
	}
	_, exact := p.groups[group]
	_, wildcard := p.groups["*"]
	return exact || wildcard
}

func Matches(userID int, group string) bool {
	return userID > 0 && PolicyForUser(userID).Allows(group)
}

func ValidateRulesJSON(raw string) ([]Rule, error) {
	var rules []Rule
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if err := common.UnmarshalJsonStr(raw, &rules); err != nil {
		return nil, fmt.Errorf("content retention rules must be a JSON array: %w", err)
	}
	return normalizeRules(rules)
}

func normalizeRules(rules []Rule) ([]Rule, error) {
	if len(rules) > MaxRules {
		return nil, fmt.Errorf("content retention rules cannot contain more than %d entries", MaxRules)
	}
	for index := range rules {
		rule := &rules[index]
		if rule.UserID <= 0 {
			return nil, fmt.Errorf("content retention rule %d has an invalid user_id", index+1)
		}
		if len(rule.Groups) == 0 || len(rule.Groups) > MaxGroupsPerRule {
			return nil, fmt.Errorf("content retention rule %d must contain 1 to %d groups", index+1, MaxGroupsPerRule)
		}
		seen := make(map[string]struct{}, len(rule.Groups))
		for groupIndex, group := range rule.Groups {
			group = strings.TrimSpace(group)
			if group == "" || len(group) > MaxGroupNameLength {
				return nil, fmt.Errorf("content retention rule %d group %d is invalid", index+1, groupIndex+1)
			}
			if _, exists := seen[group]; exists {
				return nil, fmt.Errorf("content retention rule %d contains duplicate group %q", index+1, group)
			}
			seen[group] = struct{}{}
			rule.Groups[groupIndex] = group
		}
	}
	return rules, nil
}

func ValidateOption(key, value string) error {
	switch key {
	case EnabledOption:
		if value != "true" && value != "false" {
			return errors.New("content retention enabled must be true or false")
		}
	case RulesOption:
		_, err := ValidateRulesJSON(value)
		return err
	case MaxResponseMBOption:
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || parsed < 1 || parsed > MaxResponseLimitMB {
			return fmt.Errorf("content retention response limit must be between 1 and %d MB", MaxResponseLimitMB)
		}
	case RetentionDaysOption:
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || parsed < 1 || parsed > MaxRetentionDaysLimit {
			return fmt.Errorf("content retention days must be between 1 and %d", MaxRetentionDaysLimit)
		}
	}
	return nil
}

func (current *Config) applyLegacyOption(key, value string) error {
	if err := ValidateOption(key, value); err != nil {
		return err
	}
	switch key {
	case EnabledOption:
		current.Enabled = value == "true"
	case RulesOption:
		rules, err := ValidateRulesJSON(value)
		if err != nil {
			return err
		}
		current.Rules = rules
	case MaxResponseMBOption:
		current.MaxResponseMB, _ = strconv.Atoi(strings.TrimSpace(value))
	case RetentionDaysOption:
		current.RetentionDays, _ = strconv.Atoi(strings.TrimSpace(value))
	}
	return nil
}
