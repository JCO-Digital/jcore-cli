package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func writeLocalMuPlugin(t *testing.T, dir string) string {
	t.Helper()
	if notice, err := WriteLocalMuPlugin(dir); err != nil || notice != "" {
		t.Fatalf("WriteLocalMuPlugin() = %q, %v", notice, err)
	}
	content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(LocalMuPluginFile)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestWriteLocalMuPlugin(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()

	// On without any configuration.
	content := writeLocalMuPlugin(t, dir)
	for _, want := range []string{localMuPluginMarker, "\t'mailgun',\n", "\t'smtp2go',\n", "\t'wp-mail-smtp',\n", "'mailhog'", "'local' !== wp_get_environment_type()"} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q", want)
		}
	}

	// The project's own plugins are added, without duplicates.
	viper.Set("pluginLocalDisable", []string{"my-tracker", "smtp2go"})
	content = writeLocalMuPlugin(t, dir)
	if !strings.Contains(content, "\t'my-tracker',\n") || strings.Count(content, "'smtp2go'") != 1 {
		t.Errorf("pluginLocalDisable not merged:\n%s", content)
	}

	// Without localMail only those remain, and mail is left alone.
	viper.Set("localMail", false)
	content = writeLocalMuPlugin(t, dir)
	if strings.Contains(content, "'mailgun'") || strings.Contains(content, "phpmailer_init") || !strings.Contains(content, "'my-tracker'") {
		t.Errorf("localMail = false still handles mail:\n%s", content)
	}

	// Nothing left to do: the file goes away.
	viper.Set("pluginLocalDisable", []string{})
	for range 2 {
		if _, err := WriteLocalMuPlugin(dir); err != nil {
			t.Fatal(err)
		}
		if fileExists(dir, filepath.FromSlash(LocalMuPluginFile)) {
			t.Error("the file wasn't removed")
		}
	}
}

// The names end up in PHP code.
func TestWriteLocalMuPlugin_InvalidName(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	for _, name := range []string{"x', evil(), '", "folder/plugin.php", "..", ""} {
		viper.Set("pluginLocalDisable", []string{name})
		dir := t.TempDir()
		if _, err := WriteLocalMuPlugin(dir); err == nil {
			t.Errorf("%q was accepted", name)
		}
		if fileExists(dir, filepath.FromSlash(LocalMuPluginFile)) {
			t.Errorf("%q: the file was written", name)
		}
	}
}

func TestWriteLocalMuPlugin_KeepsProjectFile(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	dir := t.TempDir()
	const own = "<?php // The project's own.\n"
	writeProjectFile(t, dir, LocalMuPluginFile, own, false)

	for _, localMail := range []bool{true, false} {
		viper.Set("localMail", localMail)
		notice, err := WriteLocalMuPlugin(dir)
		if err != nil || !strings.Contains(notice, LocalMuPluginFile) {
			t.Errorf("WriteLocalMuPlugin() = %q, %v, want a notice", notice, err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(LocalMuPluginFile))); string(got) != own {
			t.Errorf("the project's file was changed to %q", got)
		}
	}
}

// phpHarness stubs the bit of WordPress the plugin uses, loads it and
// prints what its filters do.
const phpHarness = `<?php
define( 'ABSPATH', '/' );
$hooks = array();
function wp_get_environment_type() { return getenv( 'TEST_ENV' ); }
function add_filter( $name, $callback, $priority = 10 ) { $GLOBALS['hooks'][ $name ] = $callback; }
function add_action( $name, $callback, $priority = 10 ) { add_filter( $name, $callback ); }
require $argv[1];
if ( ! $hooks ) { exit( 'nothing' ); }
class Mailer { public $Host, $Port, $SMTPAuth = true, $SMTPSecure = 'tls', $SMTPAutoTLS = true, $smtp = false; function isSMTP() { $this->smtp = true; } }
$mailer = new Mailer();
$hooks['phpmailer_init']( $mailer );
echo json_encode( array(
	$hooks['option_active_plugins']( array( 'acf/acf.php', 'smtp2go/smtp2go-wordpress-plugin.php', 'hello.php', 'mailgun/mailgun.php', 'single.php' ) ),
	$hooks['site_option_active_sitewide_plugins']( array( 'mailgun/mailgun.php' => 1, 'acf/acf.php' => 2 ) ),
	$hooks['option_active_plugins']( false ),
	$mailer,
) );
`

func TestLocalMuPlugin_Behaviour(t *testing.T) {
	php, err := exec.LookPath("php")
	if err != nil {
		t.Skip("no php")
	}
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("pluginLocalDisable", []string{"single"})
	dir := t.TempDir()
	writeLocalMuPlugin(t, dir)
	writeProjectFile(t, dir, "harness.php", phpHarness, false)

	for env, want := range map[string]string{
		"local":      `[["acf\/acf.php","hello.php"],{"acf\/acf.php":2},false,{"Host":"mailhog","Port":1025,"SMTPAuth":false,"SMTPSecure":"","SMTPAutoTLS":false,"smtp":true}]`,
		"production": "nothing",
	} {
		cmd := exec.Command(php, filepath.Join(dir, "harness.php"), filepath.Join(dir, filepath.FromSlash(LocalMuPluginFile)))
		cmd.Env = append(os.Environ(), "TEST_ENV="+env)
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != want {
			t.Errorf("%s: got %s (%v)\nwant %s", env, out, err, want)
		}
	}
}
