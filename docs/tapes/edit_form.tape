# edit_form.tape — SCR-012 edit modal (e opens edit form on a Group).
#
# Regenerate with:
#   vhs docs/tapes/edit_form.tape

Output docs/images/edit_form.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 720
Set Padding 20
Set Theme "Catppuccin Mocha"

Type "./ota"
Enter
Sleep 2s

# Jump to Groups.
Type ":"
Sleep 300ms
Type "groups"
Sleep 300ms
Enter
Sleep 2s

# Open edit modal.
Type "e"
Sleep 2500ms

# Discard and exit.
Escape
Sleep 800ms

# Quit.
Type "q"
Sleep 500ms
Enter
Sleep 1s
