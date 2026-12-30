package compute

import (
	"fmt"
	"net/url"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

type Mode string

const (
	Disabled     Mode = "disabled"
	Poll         Mode = "poll"
	RemoteAccess Mode = "remoteAccess"
)

type Config struct {
	Mode             Mode
	BaseURL          string
	ReplicaNamespace string
	PoolJoinKey      string
	Description      string
	Metadata         map[string]string
	SchedulerProps   map[string]any
}

func (c Config) Validate(namespace string) error {
	switch c.Mode {
	case Disabled:
		return nil
	case Poll:
		if c.ReplicaNamespace != "" {
			return fmt.Errorf("poll mode runs replicas in the operator namespace")
		}
	case RemoteAccess:
		if c.ReplicaNamespace == namespace {
			return fmt.Errorf("compute replica namespace must differ from the operator namespace")
		}
		if problems := validation.IsDNS1123Label(c.ReplicaNamespace); len(problems) > 0 {
			return fmt.Errorf("invalid compute replica namespace: %s", strings.Join(problems, ", "))
		}
	default:
		return fmt.Errorf("invalid Compute mode %q, expected disabled, poll or remoteAccess", c.Mode)
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("Compute requires an absolute HTTP or HTTPS base URL without credentials, query or fragment")
	}
	return nil
}

// Ship still reads this registration format when it backfills older runners.
type OperatorMetadata struct {
	PoolJoinKey    string                `json:"pool_join_key,omitempty"`
	SchedulerProps map[string]any        `json:"scheduler_props,omitempty"`
	RemoteAccess   *RemoteAccessMetadata `json:"remoteAccess,omitempty"`
}

type RemoteAccessMetadata struct {
	Enabled bool `json:"enabled"`
}

func (c Config) RegistrationMetadata() *OperatorMetadata {
	if c.Mode == Disabled {
		return nil
	}
	m := &OperatorMetadata{PoolJoinKey: c.PoolJoinKey, SchedulerProps: c.SchedulerProps}
	if c.Mode == RemoteAccess {
		m.RemoteAccess = &RemoteAccessMetadata{Enabled: true}
	}
	return m
}
