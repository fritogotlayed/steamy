package tweaks

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/fritogotlayed/steamy/internal/apperr"
	"github.com/fritogotlayed/steamy/internal/steam"
	"github.com/fritogotlayed/steamy/internal/ui"
)

// RDR2AppID is Red Dead Redemption 2's Steam app id.
const RDR2AppID = "1174180"

const privateMPFile = "startup.meta"

// rdr2StartupMeta is the private-lobby startup.meta. The shared code word is
// appended after the closing tag; players with the same word end up in the
// same session. Instructions from https://pastebin.com/r7mYw1WY.
const rdr2StartupMeta = `<?xml version="1.0" encoding="UTF-8"?>
<CDataFileMgr__ContentsOfDataFileXml>
 <disabledFiles />
 <includedXmlFiles itemType="CDataFileMgr__DataFileArray" />
 <includedDataFiles />
 <dataFiles itemType="CDataFileMgr__DataFile">
  <Item>
   <filename>platform:/data/cdimages/scaleform_platform_pc.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
  <Item>
   <filename>platform:/data/ui/value_conversion.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
  <Item>
   <filename>platform:/data/ui/widgets.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
  <Item>
   <filename>platform:/textures/ui/ui_photo_stickers.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
  <Item>
   <filename>platform:/textures/ui/ui_platform.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
  <Item>
   <filename>platform:/data/ui/stylesCatalog</filename>
   <fileType>aWeaponizeDisputants</fileType> <!-- collision -->
  </Item>
  <Item>
   <filename>platform:/data/cdimages/scaleform_frontend.rpf</filename>
   <fileType>RPF_FILE_PRE_INSTALL</fileType>
  </Item>
  <Item>
   <filename>platform:/textures/ui/ui_startup_textures.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
  <Item>
   <filename>platform:/data/ui/startup_data.rpf</filename>
   <fileType>RPF_FILE</fileType>
  </Item>
	<Item>
		<filename>platform:/boot_launcher_flow.#mt</filename>
		<fileType>STREAMING_FILE</fileType>
		<registerAs>boot_flow/boot_launcher_flow</registerAs>
		<overlay value="false" />
		<patchFile value="false" />
	</Item>
 </dataFiles>
 <contentChangeSets itemType="CDataFileMgr__ContentChangeSet" />
 <patchFiles />
</CDataFileMgr__ContentsOfDataFileXml>`

// RDR2DataDir returns the directory startup.meta goes in.
func RDR2DataDir(app steam.App) string {
	return filepath.Join(app.InstallPath(), "x64", "data")
}

// PrivateMPEnabled reports whether the private-lobby file is present.
func PrivateMPEnabled(dataDir string) (bool, error) {
	_, err := os.Stat(filepath.Join(dataDir, privateMPFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// EnablePrivateMP writes startup.meta with the given code word.
func EnablePrivateMP(dataDir, codeWord string) error {
	codeWord = strings.TrimSpace(codeWord)
	if err := validateCodeWord(codeWord); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, privateMPFile), []byte(rdr2StartupMeta+codeWord), 0o644)
}

// DisablePrivateMP removes startup.meta. Removing a file that is already gone
// is not an error.
func DisablePrivateMP(dataDir string) error {
	err := os.Remove(filepath.Join(dataDir, privateMPFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// validateCodeWord rejects an empty code word: the original accepted one,
// which silently put the player in a lobby with everyone else who left it
// blank.
func validateCodeWord(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("the code word cannot be empty")
	}
	return nil
}

// RedDeadRedemption2 toggles the private multiplayer lobby.
func RedDeadRedemption2(env Env, app steam.App) error {
	if app.InstallDir == "" {
		return apperr.New(apperr.GameNotFound, "Red Dead Redemption 2 does not appear to be installed").
			WithHint("Install it through Steam, then try again.")
	}
	dataDir := RDR2DataDir(app)
	if info, err := os.Stat(dataDir); err != nil || !info.IsDir() {
		return apperr.New(apperr.GameNotFound, fmt.Sprintf("game data folder not found: %s", dataDir)).
			WithHint("Verify the game files in Steam, then try again.")
	}

	enabled, err := PrivateMPEnabled(dataDir)
	if err != nil {
		return err
	}
	option := "enable"
	label := "Enable Private MP"
	if enabled {
		option, label = "disable", "Disable Private MP"
	}
	choice, err := choose(env.Prompt, uiOption(label, option))
	if err != nil {
		return err
	}

	switch choice {
	case "enable":
		code, err := env.Prompt.Input("What is the shared code word between players you wish to play with?", validateCodeWord)
		if errors.Is(err, ui.ErrCancelled) {
			// Ctrl+C at the code word cancels, like Ctrl+C at the menu.
			env.Log.Info("Cancelled tweak")
			return nil
		}
		if err != nil {
			return err
		}
		if err := EnablePrivateMP(dataDir, code); err != nil {
			return err
		}
		env.Log.Info("Private MP enabled. You will now play with players you share the code word with.")
	case "disable":
		if err := DisablePrivateMP(dataDir); err != nil {
			return err
		}
		env.Log.Info("Private MP disabled. You will now play in public mode.")
	default:
		env.Log.Info("Cancelled tweak")
	}
	return nil
}
