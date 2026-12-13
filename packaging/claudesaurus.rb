class Claudesaurus < Formula
  desc "Native Mac chat for local and remote Rex sessions"
  homepage "https://github.com/backyardbit/claudesaurus"
  url "@URL@"
  sha256 "@SHA256@"
  license "MIT"

  depends_on "node"

  depends_on "python@3.14"

  def install
    libexec.install Dir["*"]
    (bin/"claudesaurus").write <<~SH
      #!/bin/bash
      export PATH="#{Formula["python@3.14"].opt_libexec}/bin:$PATH"
      export CLAUDESAURUS_LAUNCHER="#{opt_bin}/claudesaurus"
      exec "#{Formula["node"].opt_bin}/node" "#{libexec}/bin/claudesaurus.mjs" "$@"
    SH
  end

  def caveats
    <<~EOS
      The first run downloads the app's runtime into ~/.local/share/claudesaurus, which takes
      about a minute. To do that ahead of time, run:
        claudesaurus --setup
      Uninstalling leaves that folder behind. Delete it to free the space.

      Claudesaurus uses your Claude Code login. If Claude Code is not logged in on this
      machine, run `claude` and then `/login` first.

      Launch `claudesaurus` on a Mac running Rex. For a remote Linux host, run
      `claudesaurus --setup` there, then `claudesaurus HOST` on your Mac.
      The Mac launcher needs Accessibility permission to follow the active pane.

      In Rex, the first run (or `claudesaurus --setup`) adds two actions to the command palette,
      to open Claudesaurus in a horizontal or vertical split. They are loaded from a marked
      block in ~/.config/rex/init.lua. To take them out, run:
        claudesaurus --remove-rex-actions
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/claudesaurus --version")
  end
end
