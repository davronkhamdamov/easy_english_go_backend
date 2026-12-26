{
  services.nginx.virtualHosts."api.easy-english.uz" = {
    enableACME = true;
    forceSSL = true;

    locations."/" = {
      proxyPass = "http://127.0.0.1:8080";
      recommendedProxySettings = true;
      extraConfig = ''
        client_max_body_size 25m;
        proxy_read_timeout 120s;
      '';
    };
  };
}
