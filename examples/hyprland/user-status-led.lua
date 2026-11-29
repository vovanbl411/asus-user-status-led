-- Add this line to your existing hyprland.lua with the other hl.bind calls.
-- Hyprland bindings repeat only when repeating = true is set.
hl.bind("XF86Display", hl.dsp.exec_cmd("~/.local/bin/user-status-led cycle"))
