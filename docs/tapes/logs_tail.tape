# logs_tail.tape — Jump to System Logs and toggle tail mode.
#
# Regenerate with:
#   vhs docs/tapes/logs_tail.tape

Output docs/images/logs_tail.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 720
Set Padding 20
Set Theme "Catppuccin Mocha"

Type "./ota"
Enter
Sleep 2s

# Command palette -> :logs
Type ":"
Sleep 500ms
Type "logs"
Sleep 500ms
Enter
Sleep 2s

# Toggle tail mode.
Type "s"
Sleep 3s
Type "s"
Sleep 1s

# Return + quit.
Escape
Sleep 500ms
Type "q"
Sleep 500ms
Enter
Sleep 1s
