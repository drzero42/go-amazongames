{ pkgs, ... }:

{
  env = {
    ENABLE_LSP_TOOL = 0; # Disable LSP for Claude Code
    CGO_ENABLED = 0;
  };

  packages = with pkgs; [
    git
    golangci-lint
    jq
  ];

  # The newest Go, for development. go.mod names the oldest supported
  # release, and CI tests on both.
  languages.go = {
    enable = true;
    package = pkgs.go_1_27;
  };

  # The full checks run at `git push`, so commits stay fast; the lighter
  # format, lint and build checks are the Claude Code hooks (.claude/hooks/).
  git-hooks.hooks = {
    go-lint = {
      enable = true;
      name = "golangci-lint run";
      entry = "golangci-lint run";
      types = [ "go" ];
      pass_filenames = false;
      stages = [ "pre-push" ];
    };
    go-test = {
      enable = true;
      name = "go test ./...";
      entry = "go test ./...";
      types = [ "go" ];
      pass_filenames = false;
      stages = [ "pre-push" ];
    };
  };

  dotenv.disableHint = true;
}
