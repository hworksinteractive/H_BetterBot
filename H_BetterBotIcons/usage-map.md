# Which icon goes where

Our icons (`src/`) and the files of the three apps that show them. `H_MakeIcons.py` reads this file: every name in an
**Ours** column must have a source in `src/`, and every source must stand here, in **Ours** or under **Kept for later**.

- Web page: `<Icon name="run-start" class="size-4" />` from `$lib/kit/Icon.svelte`.
- Phone: `Icon(H_Icons.RunStart, ...)`.
- Windows app: `hIcon("back")` in the markup strings of `app.js`.

## Web page (`H_BetterBotRobot/web/src/`)

| Where | Ours |
|---|---|
| `routes/(app)/+layout.svelte` | `home`, `map`, `drive`, `settings`, `sign-out` |
| `routes/(app)/map/+page.svelte` | `close`, `history` |
| `routes/(app)/remote/+page.svelte` | `forward`, `turn-left`, `turn-right`, `photo`, `record`, `run-stop`, `fullscreen`, `fullscreen-exit`, `light-on`, `mode-vacuum`, `mic-on`, `mic-off`, `shield-check`, `shield-off`, `lock`, `unlock`, `robot-to-dock`, `chevron-down` |
| `lib/robot/mode.ts` | `mode-vacuum`, `mode-mop`, `mode-vac-and-mop`, `mode-vac-then-mop` |
| `lib/robot/water.ts` | `water-1`, `water-2`, `water-3`, `water-4`, `water-custom` |
| `routes/login/+page.svelte` | `lock` |
| `routes/setup/+page.svelte` | `shield-check` |
| `lib/components/dashboard/BaseStationCard.svelte` | `station-wash`, `station-empty-bin`, `station-dry`, `station-dry-stop` |
| `lib/components/dashboard/CleanModeCard.svelte` | `info` |
| `lib/components/dashboard/ControlsCard.svelte` | `run-start`, `run-pause`, `run-resume`, `run-stop`, `robot-to-dock`, `robot-locate` |
| `lib/components/dashboard/StatusCard.svelte` | `battery-charging`, `battery-3`, `battery-2`, `battery-1`, `battery-0`, `suction-1`, `suction-2`, `suction-3`, `suction-4` |
| `lib/components/map/MapPanel.svelte` | `close`, `check`, `move`, `delete`, `run-start`, `floor-planks-across`, `room-rename`, `room-split`, `room-merge` |
| `lib/components/map/MapSidebar.svelte` | `edit`, `plus`, `run-start`, `target-area`, `zone-carpet`, `zone-no-go`, `zone-no-mop` |
| `lib/components/map/FloorDialog.svelte` | `floor-planks-across`, `floor-planks-down`, `floor-tile`, `floor-tatami` |
| `lib/components/system/CloudCard.svelte` | `cloud` |
| `lib/components/system/ConnectCard.svelte` | `qr-code` |
| `lib/components/system/MqttCard.svelte` | `plug` |
| `lib/components/system/PasswordCard.svelte` | `key` |
| `lib/components/system/RemoteAccessCard.svelte` | `link-away` |
| `lib/components/system/SoftwareCard.svelte` | `update` |
| `lib/components/system/SshCard.svelte` | `terminal`, `delete` |
| `lib/components/system/WaterRestoreCard.svelte` | `water-custom` |
| `lib/kit/Dialog.svelte` | `close` |
| `lib/kit/Toaster.svelte` | `loader`, `success`, `error`, `info`, `alert` |

## Phone (`H_BetterBotAndroid/mobile/src/main/java/com/hworks/hbetterbot/ui/`)

| Where | Ours |
|---|---|
| `H_AppRoot.kt` | `home`, `map`, `drive`, `settings`, `back`, `link-away` |
| `H_Common.kt` | `back`, `alert`, `battery-unknown`, `battery-charging`, `battery-3`, `battery-2`, `battery-1`, `battery-0` |
| `H_SettingsScreen.kt` | `back`, `link-away`, `alert`, `scan`, `chevron-right`, `chevron-up`, `chevron-down`, `refresh`, `external`, `sign-out` |
| `H_UpdateSheet.kt` | `alert`, `chevron-right`, `update` |
| `H_ConnectScreen.kt` | `link-home`, `link-away`, `alert`, `robot-offline`, `error`, `lock`, `update`, `home-only`, `cloud-off` |
| `H_FirstRun.kt` | `alert`, `search`, `scan`, `wifi`, `router`, `chevron-right` |
| `H_HomeScreen.kt` | `alert`, `run-stop`, `robot-to-dock`, `chevron-right`, `robot-stuck`, `passes-3`, `info`, `run-pause`, `run-resume`, `run-start`, `robot-locate`, `robot-offline`, `minus`, `plus`, `chevron-up`, `chevron-down`, `station-wash`, `station-dry`, `station-dry-stop`, `station-empty-bin`, `mode-vacuum`, `mode-mop`, `mode-vac-and-mop`, `mode-vac-then-mop`, `suction-1`, `suction-2`, `suction-3`, `suction-4`, `water-1`, `water-2`, `water-3`, `water-4`, `water-5`, `water-custom`, `passes-1`, `passes-2`, `passes-4`, `passes-5` |
| `H_SignInScreen.kt` | `alert`, `lock`, `info`, `eye`, `eye-off` |
| `H_DriveScreen.kt` | `lock`, `cloud-off`, `photo`, `run-stop`, `record`, `camera-off`, `camera-on`, `light-on`, `light-off`, `mic-on`, `mic-off`, `vacuum-off`, `mode-vacuum`, `shield-check`, `shield-off`, `robot-to-dock`, `eye`, `alert`, `battery-alert`, `forward`, `turn-left`, `turn-right` |
| `H_ScanScreen.kt` | `photo`, `light-on`, `light-off`, `info`, `close`, `photo-off` |
| `H_MapScreen.kt` | `plus`, `history`, `map-recenter`, `refresh` |
| `H_RunsUi.kt` | `close`, `mode-vacuum`, `mode-mop`, `mode-vac-and-mop`, `mode-vac-then-mop` |

## Windows app (`H_BetterBotWindows/`)

| Where | Ours |
|---|---|
| `app.js` | `back`, `check` |
| `H_TitleBar.cs` | `phone`, `menu`, `fullscreen`, `home`, `map`, `drive`, `settings` |
| `H_Icons.cs` | `phone`, `menu`, `fullscreen`, `home`, `map`, `drive`, `settings` |

## Kept for later

| Icon | Why |
|---|---|
| `target-home`, `target-rooms` | the whole home or rooms as a start target; `target-area` is in use |
| `robot`, `dock`, `robot-charging` | the robot and the dock on the map and in a status line |
| `tank-clean`, `tank-dirty` | the dock's water tanks, once the robot reports them |
| `map-trail` | the cleaning trail toggle on the map and in the run history |
| `room-order` | the room order on the map |
