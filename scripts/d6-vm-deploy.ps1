# Deploy to the owned VM using its verified host key and current database receipt.
[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $repo
try{
 $work=Join-Path $repo '.local\d6-vm'
 $d=Get-Content -LiteralPath (Join-Path $work 'database.json') -Raw | ConvertFrom-Json
 $b=Get-Content -LiteralPath (Join-Path $work 'broker.json') -Raw | ConvertFrom-Json
 $guest=[Net.IPAddress]::Parse($d.guest).ToString()
 $stage=Join-Path $work 'deploy'
 New-Item -ItemType Directory -Force -Path $stage | Out-Null
 $utf=[Text.UTF8Encoding]::new($false)
 $api=[IO.File]::ReadAllText((Join-Path $repo 'deploy\api.yaml')).Replace('127.0.0.1:18081',"$($guest):18081")
 [IO.File]::WriteAllText((Join-Path $stage 'api.yaml'),$api,$utf)
 Copy-Item -LiteralPath (Join-Path $repo 'deploy\worker.yaml') -Destination (Join-Path $stage 'worker.yaml')
 Copy-Item -LiteralPath (Join-Path $work 'fixture\identities.txt') -Destination (Join-Path $stage 'identities.txt')
 foreach($role in 'api','worker'){
  $lines=@("SLG_DSN=$($d.user):$($d.password)@tcp($($d.host):13326)/$($d.database)","SLG_INSTANCE_ID=$role-b-v1",'GIN_MODE=release')
  if($role -eq 'api'){$lines+='SLG_TEST_IDENTITIES_FILE=/etc/slg/identities.txt'}
  else{$lines+=@("SLG_PULSAR_URL=pulsar://$($b.host):16650","SLG_PULSAR_TOPIC=$($b.topic)","SLG_PULSAR_SUBSCRIPTION=$($b.subscription)","SLG_BROKER_CLOCK_URL=http://$($b.host):18080/admin/v2/brokers/health")}
  [IO.File]::WriteAllText((Join-Path $stage "$role.env"),($lines -join [char]10)+[char]10,$utf)
  $unit=@('[Unit]',"Description=SLG D6 $role B",'Wants=network-online.target','After=network-online.target','[Service]','Type=simple','User=d6','Group=d6','WorkingDirectory=/opt/slg',"EnvironmentFile=/etc/slg/$role.env","ExecStart=/opt/slg/slg -config /etc/slg/$role.yaml -action $role",'Restart=on-failure','RestartSec=3','TimeoutStopSec=15','KillSignal=SIGTERM','NoNewPrivileges=true','PrivateTmp=true','[Install]','WantedBy=multi-user.target')
  [IO.File]::WriteAllText((Join-Path $stage "slg-$role.service"),($unit -join [char]10)+[char]10,$utf)
 }
 $opts=@('-i',(Join-Path $work 'ssh\id_ed25519'),'-o',("UserKnownHostsFile="+(Join-Path $work 'ssh\known_hosts')),'-o','StrictHostKeyChecking=yes','-o','BatchMode=yes','-o','ConnectTimeout=5')
 $target="d6@$guest"
 & ssh @opts $target 'mkdir -p /home/d6/stage && chmod 700 /home/d6/stage'
 if($LASTEXITCODE){throw 'SSH prepare failed'}
 $files=@((Join-Path $work 'slg-linux'))+@(Get-ChildItem -LiteralPath $stage -File | Where-Object Extension -in '.env','.yaml','.txt','.service' | ForEach-Object FullName)
 & scp @opts @files ($target+':/home/d6/stage/')
 if($LASTEXITCODE){throw 'SCP failed'}
 & ssh @opts $target 'set -eu; sudo mkdir -p /opt/slg /etc/slg; sudo install -o root -g root -m 755 /home/d6/stage/slg-linux /opt/slg/slg; sudo install -o root -g root -m 600 /home/d6/stage/api.env /home/d6/stage/worker.env /etc/slg/; sudo install -o root -g d6 -m 640 /home/d6/stage/api.yaml /home/d6/stage/worker.yaml /home/d6/stage/identities.txt /etc/slg/; sudo install -o root -g root -m 644 /home/d6/stage/slg-api.service /home/d6/stage/slg-worker.service /etc/systemd/system/; sudo systemd-analyze verify /etc/systemd/system/slg-api.service /etc/systemd/system/slg-worker.service && sudo systemctl daemon-reload && sudo systemctl enable slg-api slg-worker && sudo systemctl restart slg-api slg-worker'
 if($LASTEXITCODE){throw 'Guest installation failed'}
 Write-Output 'VM deployment completed. Verify health and application digest separately.'
}finally{Pop-Location}
