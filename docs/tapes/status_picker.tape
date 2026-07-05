# status_picker.tape — s opens the status picker on Group Rules.
#
# Regenerate with:
#   vhs docs/tapes/status_picker.tape

Output docs/images/status_picker.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 720
Set Padding 20
Set Theme "Catppuccin Mocha"

Type "./ota"
Enter
Sleep 2s

# Jump to Group Rules.
Type ":"
Sleep 300ms
Type "grouprules"
Sleep 300ms
Enter
Sleep 2s

# Open the status picker.
Type "s"
Sleep 2500ms

# Cancel out.
Escape
Sleep 800ms

# Quit.
Type "q"
Sleep 500ms
Enter
Sleep 1s
