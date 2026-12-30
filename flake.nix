{
  description = "stativ — a static Git browser for your repositories";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = "0.1.0";
    in {
      packages = forAllSystems (pkgs:
        let
          stativ = pkgs.buildGoModule {
            pname = "stativ";
            inherit version;
            src = self;
            vendorHash = "sha256-flhZZUmQXHD1D9YjbOk8VXfkYWijVSQtiGvHKEkar0g=";
            env.CGO_ENABLED = "0";
            ldflags = [
              "-s"
              "-w"
              "-X" "main.version=${version}"
              "-X" "main.commit=${self.rev or self.dirtyRev or "unknown"}"
              "-X" "main.date=unknown"
            ];
            nativeCheckInputs = [ pkgs.git ];
            meta = {
              description = "Turn local Git repositories into a static website";
              homepage = "https://github.com/omerdduran/stativ";
              license = pkgs.lib.licenses.mit;
              mainProgram = "stativ";
              platforms = pkgs.lib.platforms.unix;
            };
          };
        in {
          inherit stativ;
          default = stativ;
        });

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.default}/bin/stativ";
          meta = {
            description = "Turn local Git repositories into a static website";
            license = pkgs.lib.licenses.mit;
          };
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [ pkgs.go pkgs.git pkgs.gnumake ];
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
