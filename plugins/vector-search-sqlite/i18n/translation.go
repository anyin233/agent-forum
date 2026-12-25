// Package i18n names the plugin's translations. The texts are in the `plugin`
// section of server/i18n/*.yaml.
package i18n

// Key returns the full translation key for a name used by this plugin.
func Key(name string) string { return "plugin.sqlite_vector_search.backend." + name }
