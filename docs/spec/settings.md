# How the settings window saves

This is how the settings window saves `config.json` and reads it again. `scripts/tlc.sh` checks the TLA+ model
`spec/tla/Settings.tla`. Each line of `spec/tla/Settings.faults` puts a bug into the model, and its rule must break.
Code places are function names.

The model is the wanted behaviour. A green run does not prove that the code is right.

## State of the window

| Part | Values | Code |
|---|---|---|
| File | a rev, one plain value, one list, the volume, an error at start | `config.json` |
| Shown | what the controls show | the page |
| Copy | the config that the window read last | `cfg` |
| Rev | the rev of the file that the window knows | `rev` |
| Late | a status that waits | `late` |
| Queue | the saves that wait; `pending` counts them | `queue`, `save` |
| Apply | the volume that the display is taking | `applying` |
| Focus | none, a field (typing, select, slider), other (checkbox, button, grip) | `document.activeElement` |
| Drag | the row that a grip holds | `sortable` |

## Events

| Event | Effect | Code |
|---|---|---|
| hand edit | the file changes, then a status goes to the window | `Service.update`, `Service.watch` |
| status with a new rev | read the config and draw it; it waits while a save or an apply runs, or a field has the focus. An edit that breaks the file shows its error, and the error goes when the file is good | `settingsStatus`, `fileError` |
| focus leaves a control | the status that waits is taken again | the `focusout` listener |
| value change | one save job | `save` |
| drop at a new place | the list draws at once, then a save job and a new read | `tickerEdit`, `viewSave` |
| save job | read rev and config, change, save with that rev; "file changed" starts again | `write`, `Service.SaveConfig` |
| failed save | read the config again, put the controls back, show the error on the mark | `save`, `mark` |
| Apply | Go writes the volume to the file, then the display takes it or refuses it | `applyVolume`, `Service.ApplyVolume` |
| refused volume | a save job writes the old volume back; Apply stays | `applyVolume` |

## Rules

| Rule | Code | TLA+ | Fixed by |
|---|---|---|---|
| When the events stop and the focus leaves, the window shows the file. A volume that is not saved shows with Apply. | `settingsStatus`, the `focusout` listener, `save`, `write` | `Settings` SettingsConverge | 5324b94 |
| A list item that a hand edit added stays in the file. | `Service.SaveConfig`, `write`, `tickerEdit`, `byKeys` | `Settings` NoLostItem | 4301ede |
| With no apply and no save that waits, the file has the volume of the display. A failed restore is the exception. | `applyVolume`, `Service.ApplyVolume` | `Settings` VolumeTruth | ab4f4be, 8d8e6ef |
| "Saved" shows only after a good write of that control. A mark has the error tone only while it shows an error. | `save`, `mark`, `clear`, `applyVolume` | `Settings` HonestMark | 1b9b4bb |
| The row that a drag holds stays in the list until the drop. | `sortable`, `held`, `renderViews`, `renderTickers` | `Settings` DropKept | c06d8c2 |

## Faults

Each fault has a line in `Settings.faults`. A fix commit or the code guards against it.

| Fault in the model | Rule that breaks | The code |
|---|---|---|
| A focus change does not ask again. | SettingsConverge | fixed by 5324b94 |
| A good save does not draw what it wrote. | SettingsConverge | fixed by b986283 |
| A late status sets its old rev. | SettingsConverge | fixed by 9c7aa76: it asks Go for the rev |
| The reorder replaces the list with the keys of the window. | NoLostItem | fixed by 4301ede |
| A save writes with no rev check. | NoLostItem | the check is there |
| A refused volume stays in the file. | VolumeTruth | fixed by ab4f4be and 8d8e6ef |
| The old volume is read after the display answers. | VolumeTruth | fixed by 8d8e6ef |
| Apply is free before the restore ends. | VolumeTruth | fixed by 8d8e6ef |
| A good write keeps the error tone of the file error. | HonestMark | fixed by 1b9b4bb |
| The restore of a volume shows "Saved". | HonestMark | the restore is silent |
| A list draws during a drag. | DropKept | fixed by c06d8c2 |
| A list draws between the press on the grip and the first move. | DropKept | fixed by 5253bcf |

## Not in the model

- The display gives no answer in 60 s. The window keeps the new volume in the file, so VolumeTruth cannot hold there.
- The config watch of `Service.watch`. The model sends a status after each hand edit.
- A hand edit between `saveConfig` and the next `configRev` in `write`. The window takes its rev and does not draw it.
- The error of the file that comes or goes with a hand edit. The model clears it only at a good save.
- A refused Show or Fetch now, whose error goes at the next press.
- A number field with the focus keeps what the person types (`fill`).
- The move menu, a remove by the person, and the Retry of a save, which is the same change again.

## Bounds

A person action is a value change, a press on a grip or a press on Apply. Each config checks all rules.

| Config | Hand edits | Person actions | Disk errors | File error at start |
|---|---|---|---|---|
| `Settings_all` (also used for the faults) | 2 | 2 | 0 | both |
| `Settings_fail` | 1 | 2 | 1 | both |
| `Settings_more` | 1 | 3 | 0 | no |

One drag stands for all drags: the last row goes to the top. A write starts again once after "file changed"; the code
does it 3 times.
