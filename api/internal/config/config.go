package config

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultSessionTTL = 7 * 24 * time.Hour

type Config struct {
	Address     string
	Environment Environment
	EnvironmentVariable
}

type EnvironmentVariable struct {
	DatabaseURL             string
	RedisURL                string
	LookupKey               []byte
	LookupKeyVersion        int
	LookupKeys              map[int][]byte
	EncryptionKey           []byte
	EncryptionKeyVersion    int
	EncryptionKeys          map[int][]byte
	RateLimitHMACKey        []byte
	RateLimitHMACKeyVersion int
	RateLimitHMACKeys       map[int][]byte
	AllowedOrigins          []string
	TrustedProxies          []netip.Prefix
	SessionCookieDomain     string
	SessionCookieSecure     bool
	SessionTTL              time.Duration
}

func Load(lookup func(string) string) (Config, error) {
	cfg := Config{}

	port, err := parsePort(lookup("PORT"))
	if err != nil {
		return Config{}, err
	}
	cfg.Address = ":" + port

	// Environment
	environment, err := parseEnvironment(lookup("ENVIRONMENT"))
	if err != nil {
		return Config{}, err
	}
	cfg.Environment = environment

	// Database
	databaseURL := lookup(DefaultDatabaseURLKey)
	if databaseURL == "" {
		return Config{}, ErrDatabaseURLNotSet
	}
	cfg.DatabaseURL = databaseURL

	// Redis
	redisURL := lookup(DefaultRedisURLKey)
	if redisURL == "" {
		return Config{}, ErrRedisURLNotSet
	}
	cfg.RedisURL = redisURL

	// Encryption
	encryptionKey := lookup(DefaultEncryptionSecretKey)
	encryptionKeyVersionRaw := lookup(DefaultEncryptionSecretVersion)

	if encryptionKey == "" || encryptionKeyVersionRaw == "" {
		return Config{}, ErrEncryptionSecretNotSet
	}
	// len([]byte) counts bytes, not runes, so multibyte chars are accounted
	// for. AES-GCM only accepts 16, 24 or 32 byte keys.
	switch len([]byte(encryptionKey)) {
	case 16, 24, 32:
	default:
		return Config{}, ErrInvalidEncryptionKey
	}
	encryptionKeyVersion, err := strconv.Atoi(encryptionKeyVersionRaw)
	if err != nil {
		return Config{}, fmt.Errorf("%w: %w", ErrInvalidEncryptionVersion, err)
	}
	if encryptionKeyVersion <= 0 {
		return Config{}, ErrInvalidEncryptionVersion
	}
	if encryptionKeyVersion > MaxEncryptionSecretKeyVersions {
		return Config{}, ErrInvalidEncryptionKey
	}

	cfg.EncryptionKey = []byte(encryptionKey)
	cfg.EncryptionKeyVersion = encryptionKeyVersion
	cfg.EncryptionKeys = map[int][]byte{encryptionKeyVersion: cfg.EncryptionKey}

	if rawPreviousKeys := lookup(DefaultPreviousEncryptionKeys); rawPreviousKeys != "" {
		var previousKeys map[string]string
		if err := json.Unmarshal([]byte(rawPreviousKeys), &previousKeys); err != nil {
			return Config{}, fmt.Errorf("%w: %w", ErrInvalidPreviousEncryptionKeys, err)
		}
		for rawVersion, previousKey := range previousKeys {
			version, err := strconv.Atoi(rawVersion)
			if err != nil || version <= 0 || version == encryptionKeyVersion || version > MaxLookupKeyVersions {
				return Config{}, ErrInvalidPreviousEncryptionKeys
			}
			switch len([]byte(previousKey)) {
			case 16, 24, 32:
			default:
				return Config{}, ErrInvalidPreviousEncryptionKeys
			}
			cfg.EncryptionKeys[version] = []byte(previousKey)
		}
	}

	// Lookup
	lookupKey := lookup(DefaultLookupSecretKey)
	lookupKeyVersionRaw := lookup(DefaultLookupSecretVersion)
	if lookupKey == "" || lookupKeyVersionRaw == "" {
		return Config{}, ErrLookupSecretNotSet
	}

	if len([]byte(lookupKey)) < 16 {
		return Config{}, ErrInvalidLookupKey
	}
	lookupKeyVersion, err := strconv.Atoi(lookupKeyVersionRaw)
	if err != nil {
		return Config{}, fmt.Errorf("%w: %w", ErrInvalidLookupKeyVersion, err)
	}
	if lookupKeyVersion <= 0 {
		return Config{}, ErrInvalidLookupKeyVersion
	}
	if lookupKeyVersion > MaxLookupKeyVersions {
		return Config{}, ErrInvalidLookupKeyVersion
	}

	cfg.LookupKey = []byte(lookupKey)
	cfg.LookupKeyVersion = lookupKeyVersion
	cfg.LookupKeys = map[int][]byte{lookupKeyVersion: cfg.LookupKey}

	if rawPreviousKeys := lookup(DefaultPreviousLookupKeys); rawPreviousKeys != "" {
		var previousKeys map[string]string
		if err := json.Unmarshal([]byte(rawPreviousKeys), &previousKeys); err != nil {
			return Config{}, fmt.Errorf("%w: %w", ErrInvalidPreviousLookupKeys, err)
		}
		for rawVersion, previousKey := range previousKeys {
			version, err := strconv.Atoi(rawVersion)
			if err != nil || version <= 0 || version == lookupKeyVersion || len([]byte(previousKey)) < 16 || version > MaxLookupKeyVersions {
				return Config{}, ErrInvalidPreviousLookupKeys
			}
			cfg.LookupKeys[version] = []byte(previousKey)
		}
	}

	// Rate limit HMAC key (optional; defaults to domain-separated derivation from LookupKey)
	if err := loadRateLimitHMACConfig(lookup, &cfg); err != nil {
		return Config{}, err
	}

	allowedOrigins, err := parseAllowedOrigins(lookup("ALLOWED_ORIGINS"))
	if err != nil {
		return Config{}, err
	}
	cfg.AllowedOrigins = allowedOrigins

	trustedProxies, err := parseTrustedProxies(lookup("TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	cfg.TrustedProxies = trustedProxies

	cfg.SessionCookieDomain = strings.TrimSpace(lookup("SESSION_COOKIE_DOMAIN"))
	if rawSecure := strings.TrimSpace(lookup("SESSION_COOKIE_SECURE")); rawSecure == "" {
		cfg.SessionCookieSecure = cfg.Environment == ProductionEnvironment
	} else {
		secure, err := strconv.ParseBool(rawSecure)
		if err != nil {
			return Config{}, fmt.Errorf("%w: %w", ErrInvalidSessionCookieSecure, err)
		}
		cfg.SessionCookieSecure = secure
	}

	if rawTTL := strings.TrimSpace(lookup("SESSION_TTL")); rawTTL == "" {
		cfg.SessionTTL = DefaultSessionTTL
	} else {
		ttl, err := time.ParseDuration(rawTTL)
		if err != nil || ttl <= 0 {
			return Config{}, ErrInvalidSessionTTL
		}
		cfg.SessionTTL = ttl
	}

	return cfg, nil
}

func loadRateLimitHMACConfig(lookup func(string) string, cfg *Config) error {
	rawKey := lookup(DefaultRateLimitHMACKey)
	rawVersion := strings.TrimSpace(lookup(DefaultRateLimitHMACVersion))
	if rawKey == "" {
		mac := hmac.New(sha256.New, cfg.LookupKey)
		_, _ = mac.Write([]byte("versum:ratelimit:email:v1"))
		derived := mac.Sum(nil)
		cfg.RateLimitHMACKey = derived
		cfg.RateLimitHMACKeyVersion = 1
		cfg.RateLimitHMACKeys = map[int][]byte{1: derived}
		return nil
	}
	if len([]byte(rawKey)) < 16 {
		return ErrInvalidRateLimitHMACKey
	}
	version := 1
	if rawVersion != "" {
		parsed, err := strconv.Atoi(rawVersion)
		if err != nil || parsed <= 0 || parsed > MaxLookupKeyVersions {
			return ErrInvalidRateLimitHMACVersion
		}
		version = parsed
	}
	cfg.RateLimitHMACKey = []byte(rawKey)
	cfg.RateLimitHMACKeyVersion = version
	cfg.RateLimitHMACKeys = map[int][]byte{version: cfg.RateLimitHMACKey}

	if rawPrev := lookup(DefaultPreviousRateLimitKeys); rawPrev != "" {
		var prev map[string]string
		if err := json.Unmarshal([]byte(rawPrev), &prev); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidPreviousRateLimitKeys, err)
		}
		for rawVer, prevKey := range prev {
			ver, err := strconv.Atoi(rawVer)
			if err != nil || ver <= 0 || ver == version || ver > MaxLookupKeyVersions || len([]byte(prevKey)) < 16 {
				return ErrInvalidPreviousRateLimitKeys
			}
			cfg.RateLimitHMACKeys[ver] = []byte(prevKey)
		}
	}
	return nil
}

func parseAllowedOrigins(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		u, err := url.Parse(item)
		if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, ErrInvalidAllowedOrigins
		}
		origins = append(origins, strings.ToLower(u.Scheme)+"://"+strings.ToLower(u.Host))
	}
	return origins, nil
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return nil, ErrInvalidTrustedProxies
		}
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil || !p.IsValid() {
				return nil, ErrInvalidTrustedProxies
			}
			prefixes = append(prefixes, p.Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil || !addr.IsValid() {
			return nil, ErrInvalidTrustedProxies
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}
