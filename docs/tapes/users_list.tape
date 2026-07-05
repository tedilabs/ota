# users_list.tape — Users list, incremental filter, open detail.
#
# Regenerate with:
#   vhs docs/tapes/users_list.tape
#
# Requires OKTA_ORG_URL / OKTA_API_TOKEN in the shell that runs vhs
# (recommend a Developer tenant with a few seeded users).

Output docs/images/users_list.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 720
Set Padding 20
Set Theme "Catppuccin Mocha"

Type "./ota"
Enter
Sleep 2s

# Land on Users list (SCR-010).
Sleep 1s

# Incremental filter demo.
Type "/"
Sleep 500ms
Type "al"
Sleep 1s
Escape
Sleep 500ms

# Open detail (d) then return.
Type "d"
Sleep 2s
Escape
Sleep 500ms

# Quit.
Type "q"
Sleep 500ms
Enter
Sleep 1s
