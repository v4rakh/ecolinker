{
  description = "ecolinker flake";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    flake-parts.url = "github:hercules-ci/flake-parts";
  };

  outputs =
    inputs@{
      flake-parts,
      nixpkgs,
      self,
      ...
    }:
    flake-parts.lib.mkFlake { inherit inputs; } {
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];

      perSystem =
        { pkgs, ... }:
        let
          version = "0.4.2";
        in
        {
          packages = {
            default = pkgs.buildGoModule {
              pname = "ecolinker";
              version = version;
              pwd = ./.;
              src = ./.;
              go = pkgs.go_1_26;
              doCheck = false;
              vendorHash = "sha256-OYD+Ki2J9ODDh+PPyMWqx82oCjdgtHaSd9fxItHMAdA=";
              ldflags = [
                "-s"
                "-w"
              ];
            };
          };

          devShells.default = pkgs.mkShell {
            packages = with pkgs; [
              git-cliff
              gnumake
              go_1_26
              golangci-lint
              govulncheck
              grype
            ];
          };
        };

      flake = {
        nixosModules.default = import ./nix/module.nix {
          inherit self;
          lib = nixpkgs.lib;
        };

        homeManagerModules.default = import ./nix/hm-module.nix {
          inherit self;
          lib = nixpkgs.lib;
        };
      };
    };
}
