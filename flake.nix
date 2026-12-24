{
  description = "ecolinker flake";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    flake-parts.url = "github:hercules-ci/flake-parts";
    versync = {
      url = "git+https://git.myservermanager.com/varakh/versync?ref=refs/tags/v0.2.0";
      inputs.nixpkgs.follows = "nixpkgs";
    };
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
        {
          pkgs,
          config,
          inputs',
          ...
        }:
        let
          version = "0.5.2";
        in
        {
          packages.server = pkgs.buildGoModule {
            pname = "ecolinker";
            inherit version;
            src = ./.;
            go = pkgs.go_1_26;
            doCheck = false;
            env.CGO_ENABLED = "0";
            ldflags = [
              "-s"
              "-w"
            ];
            vendorHash = "sha256-4igchUsqxhBP4+Z1o0tHe5AUY3n5KeAMV8oTNSVjFyc=";
          };

          packages.default = config.packages.server;

          packages.oci = pkgs.dockerTools.buildLayeredImage {
            name = "ecolinker";
            tag = "build";
            contents = [ pkgs.cacert ];
            config = {
              Entrypoint = [ "${config.packages.server}/bin/ecolinker" ];
              Cmd = [
                "server"
                "serve"
              ];
              User = "65532:0";
              Env = [
                # listen on all interfaces, otherwise published ports are not reachable
                "SERVER_LISTEN="
                "PROMETHEUS_LISTEN="
                "SERVER_PORT=8080"
                "SSL_CERT_FILE=${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt"
                # time.LoadLocation needs the zone database, which the distroless base used to provide
                "ZONEINFO=${pkgs.tzdata}/share/zoneinfo"
              ];
              ExposedPorts = {
                "8080/tcp" = { };
              };
              Labels = {
                "maintainer" = "Varakh <varakh@varakh.de>";
                "description" = "ecolinker";
                "org.opencontainers.image.authors" = "Varakh";
                "org.opencontainers.image.vendor" = "Varakh";
                "org.opencontainers.image.title" = "ecolinker";
                "org.opencontainers.image.description" = "ecolinker";
                "org.opencontainers.image.source" = "https://git.myservermanager.com/varakh/ecolinker";
              };
            };
          };

          devShells.default = pkgs.mkShell {
            packages = with pkgs; [
              curl
              git-cliff
              gnumake
              go_1_26
              golangci-lint
              govulncheck
              grype
              jq
              openssh
              inputs'.versync.packages.default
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
