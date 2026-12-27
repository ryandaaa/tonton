#!/usr/bin/env python3
"""Software-decoded libVLC 3.0 memory-output benchmark; no physical audio/GPU claim.

Use generated fixture produced by same Tonton media-gate filter.
Requires installed libVLC 3.0 runtime and its decoder plugins.
"""
import argparse, ctypes as C, json, os, resource, statistics, threading, time
from pathlib import Path

p=argparse.ArgumentParser()
p.add_argument("fixture",type=Path)
p.add_argument("--width",type=int,default=1280)
p.add_argument("--height",type=int,default=720)
p.add_argument("--cycles",type=int,default=20)
p.add_argument("--mode",choices=("paused","playing"),default="paused")
args=p.parse_args()
assert args.fixture.is_file()
assert args.width in (1280,1920) and args.height in (720,1080)
assert 1<=args.cycles<=60
w,h=args.width,args.height
lib=C.CDLL("libvlc.so.5")
def func(name,args,ret):
 f=getattr(lib,name); f.argtypes=args;f.restype=ret;return f
P=C.c_void_p
new=func("libvlc_new",[C.c_int,C.POINTER(C.c_char_p)],P)
release=func("libvlc_release",[P],None)
version=func("libvlc_get_version",[],C.c_char_p)
media_path=func("libvlc_media_new_path",[P,C.c_char_p],P)
media_release=func("libvlc_media_release",[P],None)
player_new=func("libvlc_media_player_new_from_media",[P],P)
player_release=func("libvlc_media_player_release",[P],None)
play=func("libvlc_media_player_play",[P],C.c_int)
pause=func("libvlc_media_player_set_pause",[P,C.c_int],None)
stop=func("libvlc_media_player_stop",[P],None)
seek=func("libvlc_media_player_set_time",[P,C.c_int64],None)
next_frame=func("libvlc_media_player_next_frame",[P],None)
position=func("libvlc_media_player_get_time",[P],C.c_int64)
length=func("libvlc_media_player_get_length",[P],C.c_int64)
state=func("libvlc_media_player_get_state",[P],C.c_int)
setfmt=func("libvlc_video_set_format",[P,C.c_char_p,C.c_uint,C.c_uint,C.c_uint],None)
LOCK=C.CFUNCTYPE(P,P,C.POINTER(P))
UNLOCK=C.CFUNCTYPE(None,P,P,C.POINTER(P))
DISPLAY=C.CFUNCTYPE(None,P,P)
setcb=func("libvlc_video_set_callbacks",[P,LOCK,UNLOCK,DISPLAY,P],None)

def rss():
 with open("/proc/self/status") as f:
  for line in f:
   if line.startswith("VmRSS:"):
    return int(line.split()[1])
 return 0

def cpu():
 r=resource.getrusage(resource.RUSAGE_SELF)
 return r.ru_utime+r.ru_stime

# VLC's RV32 bytes on little endian are B,G,R,X. Provide a 32-byte
# aligned preallocated buffer (pitch multiple of 32). No unbounded samples.
pitch=w*4
storage=C.create_string_buffer(pitch*h+31)
address=(C.addressof(storage)+31)&~31
pixels=(C.c_ubyte*(pitch*h)).from_address(address)
changed=threading.Condition()
latest=(-1,0,0)
marker_hist=[]
frame_count=0
callback_error=None
buffer_lock=threading.Lock()
decoded={}
picture_id=0
@LOCK
def lock(_,planes):
 global picture_id
 buffer_lock.acquire()
 picture_id+=1
 planes[0]=address
 # The picture ID is an opaque callback token; use unique IDs so a
 # delayed display callback can never be mistaken for a new decode.
 return picture_id

@UNLOCK
def unlock(_,picture,planes):
 global callback_error
 try:
  rgb=[0,0,0]
  for y in range(h//2-12,h//2+13):
   for x in range(w//2-12,w//2+13):
    i=y*pitch+x*4
    rgb[0]+=pixels[i+2];rgb[1]+=pixels[i+1];rgb[2]+=pixels[i]
  marker=-1
  for i,n in enumerate(rgb):
   if n>60*625 and n>2*rgb[(i+1)%3] and n>2*rgb[(i+2)%3]:marker=i
  with changed:
   decoded[int(picture)]=marker
   # Dropped pictures may never be displayed. Keep only 64 tokens.
   while len(decoded)>64:decoded.pop(next(iter(decoded)))
 except BaseException as e:callback_error=str(e)
 finally:buffer_lock.release()

@DISPLAY
def display(_,picture):
 global latest,frame_count,callback_error
 try:
  now=time.perf_counter()
  with changed:
   marker=decoded.pop(int(picture),None)
   if marker is None:return
   frame_count+=1
   latest=(marker,now,frame_count)
   if not marker_hist or marker_hist[-1][0]!=marker:
    marker_hist.append((marker,now))
    if len(marker_hist)>100:del marker_hist[0]
   changed.notify_all()
 except BaseException as e:
  callback_error=str(e)

def wait(label,timeout,predicate):
 end=time.perf_counter()+timeout
 while time.perf_counter()<end:
  if callback_error:raise RuntimeError(callback_error)
  if state(player) in (6,7):raise RuntimeError(f"VLC terminal state {state(player)} during {label}")
  if predicate():return
  # Match the Tonton test's nominal poll cadence (actual Go UI render time differs).
  time.sleep(.015)
 raise TimeoutError(f"{label}; time={position(player)} state={state(player)} latest={latest} hist={marker_hist[-8:]}")

options=[b"--ignore-config",b"--no-one-instance",b"--no-media-library",b"--no-plugins-cache",b"--no-video-title-show",b"--no-osd",b"--no-sub-autodetect-file",b"--avcodec-hw=none",b"--aout=dummy",b"--vout=vmem",b"--verbose=2" if os.getenv("VLC_BENCH_VERBOSE") else b"--quiet"]
# Memory callback output is not whole VLC desktop renderer or physical audio.
before=rss();cpu0=cpu();begin=time.perf_counter()
instance=new(len(options),(C.c_char_p*len(options))(*options))
if not instance:raise RuntimeError("libvlc_new failed")
media=None;player=None
try:
 media=media_path(instance,os.fsencode(args.fixture.resolve()))
 if not media:raise RuntimeError("libvlc_media_new_path failed")
 player=player_new(media)
 if not player:raise RuntimeError("libvlc_media_player_new_from_media failed")
 setcb(player,lock,unlock,display,None)
 setfmt(player,b"RV32",w,h,pitch)
 if play(player)!=0:raise RuntimeError("play failed")
 wait("first actual red frame",8,lambda:latest[0]==0 and latest[2]>0)
 first=time.perf_counter()-begin
 if abs(length(player)-30_000)>500:raise RuntimeError(f"unexpected duration {length(player)}")
 peak=rss();seeks=[];position_deltas=[];cycles_begin=time.perf_counter()
 for i in range(args.cycles):
  target=((10+i*8)%24)*1000+500
  want=(target//2000)%3
  if args.mode=="paused":
   pause(player,1)
   wait(f"cycle {i+1} confirmed paused state",2,lambda:state(player)==4)
  # Require a rendered marker from AFTER seek invocation, not just
  # a cached media clock target. Targets alternate colors.
  prior=latest[2];start=time.perf_counter()
  if args.mode=="paused" and latest[0]==want:
   raise RuntimeError(f"cycle {i+1} pre-seek already has target marker")
  seek(player,target)
  if os.getenv("VLC_NEXT_FRAME"):
   time.sleep(.10)
   next_frame(player)
  wait(f"cycle {i+1} {args.mode} seek target={target}",4,lambda:latest[0]==want and latest[2]>prior and -250<=position(player)-target<=(250 if args.mode=="paused" else 1250))
  seeks.append((time.perf_counter()-start)*1000)
  position_deltas.append(position(player)-target)
  if args.mode=="paused":pause(player,0)
  wait(f"cycle {i+1} resume",3,lambda:position(player)>=target+300)
  peak=max(peak,rss())
 elapsed=time.perf_counter()-cycles_begin
 stop(player)
 player_release(player);player=None
 media_release(media);media=None
 release(instance);instance=None
 after=rss()
 sorted_s=sorted(seeks)
 print(json.dumps({"version":version().decode(),"fixture":str(args.fixture),"source_resolution":[w,h],"first_actual_frame_ms":first*1000,"seek_cycles":args.cycles,"seek_mode":args.mode,"max_abs_observed_position_delta_ms":max(abs(x) for x in position_deltas),"position_deltas_ms":position_deltas,"observation_window_ms":[-250,250 if args.mode=="paused" else 1250],"seek_p50_ms":statistics.median(seeks),"seek_p95_ms":sorted_s[max(0,int(len(seeks)*.95)-1)],"seek_max_ms":max(seeks),"elapsed_cycles_s":elapsed,"rss_before_kib":before,"rss_peak_kib":peak,"rss_after_kib":after,"process_cpu_s":cpu()-cpu0,"frames_displayed":frame_count,"output":"libVLC RV32 memory callback, software decode, dummy audio; not desktop GPU/audio"},indent=2))
finally:
 if player:stop(player);player_release(player)
 if media:media_release(media)
 if instance:release(instance)
