package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/0xtaichim/mget/internal/config"
)

func newConfigCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage configuration",
		Long:  "Manage configuration.\n\nKeys:\n" + keyHelp(),
	}
	keyCompletion := func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return config.KeyNames(), cobra.ShellCompDirectiveNoFileComp
	}

	set := &cobra.Command{
		Use:               "set KEY VALUE",
		Short:             "Set a configuration value (an empty value clears optional keys)",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: keyCompletion,
		RunE: handler(func(_ *cobra.Command, args []string) error {
			key, err := config.LookupKey(args[0])
			if err != nil {
				return err
			}
			// Loads without env overrides so an env-provided key is never persisted.
			store := a.store()
			cfg, err := store.LoadFile()
			if err != nil {
				return err
			}
			if err := cfg.Set(key, args[1]); err != nil {
				return err
			}
			if err := store.Save(cfg); err != nil {
				return err
			}
			fmt.Fprintf(a.env.Stderr, "Set %s = %s\n", key.Name, cfg.Display(key))
			return nil
		}),
	}

	get := &cobra.Command{
		Use:               "get KEY",
		Short:             "Get a configuration value (secrets are printed in clear text)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: keyCompletion,
		RunE: handler(func(_ *cobra.Command, args []string) error {
			key, err := config.LookupKey(args[0])
			if err != nil {
				return err
			}
			cfg, err := a.store().Load()
			if err != nil {
				return err
			}
			fmt.Fprintln(a.env.Stdout, cfg.Get(key))
			return nil
		}),
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List all configuration values as JSON (secrets masked)",
		Args:  cobra.NoArgs,
		RunE: handler(func(*cobra.Command, []string) error {
			cfg, err := a.store().Load()
			if err != nil {
				return err
			}
			values := make(map[string]string)
			for _, k := range config.Keys() {
				values[k.Name] = cfg.Display(k)
			}
			return a.printJSON(values)
		}),
	}

	reset := &cobra.Command{
		Use:   "reset",
		Short: "Reset configuration to defaults",
		Args:  cobra.NoArgs,
		RunE: handler(func(*cobra.Command, []string) error {
			if err := a.store().Save(config.Default()); err != nil {
				return err
			}
			fmt.Fprintln(a.env.Stderr, "Configuration reset to defaults")
			return nil
		}),
	}

	path := &cobra.Command{
		Use:   "path",
		Short: "Print the configuration file path",
		Args:  cobra.NoArgs,
		RunE: handler(func(*cobra.Command, []string) error {
			fmt.Fprintln(a.env.Stdout, a.store().Path)
			return nil
		}),
	}

	cmd.AddCommand(set, get, list, reset, path)
	return cmd
}

func keyHelp() string {
	var b strings.Builder
	for _, k := range config.Keys() {
		fmt.Fprintf(&b, "  %-30s %s\n", k.Name, k.Help)
	}
	return strings.TrimRight(b.String(), "\n")
}
