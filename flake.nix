{
  # glyph — `nix run github:akira-toriyama/glyph` or `nix profile install`.
  #
  # vendorHash pins the vendored go modules; when go.mod/go.sum change, run
  # `sh scripts/repin-vendorhash.sh` (the hub's fleet-repin runs it on
  # dependabot branches).
  description = "sigil-driven commit-lint, semver, and release notes for squash-merge repos";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
        # Source/nix builds report a "dev" version identified by the commit;
        # tagged releases carry their real version via goreleaser (see
        # .goreleaser.yaml). Deriving the commit here avoids a hardcoded, stale
        # version string.
        version = "dev";
        rev = self.shortRev or self.dirtyShortRev or "unknown";
        v = "github.com/akira-toriyama/glyph/v8/internal/version";
      in
      {
        packages.default = pkgs.buildGoModule {
          pname = "glyph";
          inherit version;
          src = ./.;
          # go.sum sha256: 6e5f7c4099ddac5c5ad895135cc9c3addb91bf032adcba3a265fe0b145a9887a
          # vendor/modules.txt sha256: 3f949d4f524bbb8b89c2fb08ecf1c20cf1b7eb9065578dee8de70baa9e889b76
          vendorHash = "sha256-PqHkG+A0l4Ii1/kEXKsv+SVIJ0/5FxPz1gfB+NejGaY=";
          ldflags = [
            "-s" "-w"
            "-X ${v}.Version=${version}"
            "-X ${v}.Commit=${rev}"
          ];
          subPackages = [ "cmd/glyph" ];
          meta = with pkgs.lib; {
            description = "sigil-driven commit-lint, semver, and release notes for squash-merge repos";
            homepage = "https://github.com/akira-toriyama/glyph";
            license = licenses.mit;
            mainProgram = "glyph";
          };
        };

        apps.default = flake-utils.lib.mkApp {
          drv = self.packages.${system}.default;
          name = "glyph";
        };

        devShells.default = pkgs.mkShell {
          # GOTOOLCHAIN stays auto here: a pkgs.go older than go.mod's `toolchain`,
          # the Go CI and the release build with, fetches and runs that one, and a
          # newer pkgs.go runs itself. scripts/check.sh sets GOTOOLCHAIN to run
          # under CI's. Not a pinned go_1_xx — nixpkgs removes EOL versions.
          packages = [ pkgs.go pkgs.golangci-lint pkgs.goreleaser pkgs.jq ];
        };
      });
}
