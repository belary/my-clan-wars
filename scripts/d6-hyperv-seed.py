import argparse
import io
import pathlib
import sys
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / ".local/d6-vm/pydeps"))
import pycdlib

root = pathlib.Path(__file__).resolve().parents[1] / ".local/d6-vm"
key = (root / "ssh/id_ed25519.pub").read_text().strip()
user = f"""#cloud-config
hostname: slg-d6-app-b
manage_etc_hosts: true
ssh_pwauth: false
disable_root: true
users:
  - name: d6
    groups: [adm, sudo]
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    lock_passwd: true
    ssh_authorized_keys:
      - {key}
growpart:
  mode: auto
  devices: ['/']
resize_rootfs: true
"""
network = """version: 2
ethernets:
  eth0:
    match:
      macaddress: '00:15:5d:24:70:02'
    set-name: eth0
    dhcp4: false
    addresses: [192.168.247.2/24]
    routes:
      - to: default
        via: 192.168.247.1
    nameservers:
      addresses: [1.1.1.1, 8.8.8.8]
"""
files = {"user-data": user,
         "meta-data": "instance-id: slg-d6-hyperv-b-20261219\nlocal-hostname: slg-d6-app-b\n",
         "network-config": network}
parser=argparse.ArgumentParser()
parser.add_argument("--default-switch", action="store_true")
args=parser.parse_args()
if args.default_switch:
    files["network-config"]="version: 2\nethernets:\n  eth0:\n    match:\n      macaddress: '00:15:5d:24:70:02'\n    set-name: eth0\n    dhcp4: true\n"
target = root / ("seed-default.iso" if args.default_switch else "seed.iso")
if target.exists():
    raise SystemExit("Seed already exists. Preserve the original instance identity.")
iso = pycdlib.PyCdlib()
iso.new(interchange_level=3, joliet=3, rock_ridge="1.09", vol_ident="cidata")
for index, (name, text) in enumerate(files.items()):
    data = text.encode()
    iso.add_fp(io.BytesIO(data), len(data), iso_path=f"/FILE{index}.;1",
               rr_name=name, joliet_path="/" + name)
iso.write(str(target))
iso.close()
print("Created seed.iso with public SSH key only.")
