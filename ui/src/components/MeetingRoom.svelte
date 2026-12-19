<script lang="ts">
  // The meeting itself: the browser joins the company's own LiveKit server with the short token Hearth signed, and the call runs
  // between the two. Hearth carries no media.
  import { onDestroy, onMount } from 'svelte';
  import { Room, RoomEvent, Track, type RemoteTrack, type Participant } from 'livekit-client';

  let { url, token, name }: { url: string; token: string; name: string } = $props();

  let room: Room | null = null;
  let phase = $state<'joining' | 'live' | 'left' | 'failed'>('joining');
  let err = $state('');
  let mic = $state(true);
  let cam = $state(true);
  let sharing = $state(false);
  let people = $state<string[]>([]);
  let stage = $state<HTMLDivElement>();

  function tile(id: string, label: string): HTMLDivElement {
    let t = stage!.querySelector<HTMLDivElement>(`[data-tile="${CSS.escape(id)}"]`);
    if (!t) {
      t = document.createElement('div');
      t.className = 'tile';
      t.dataset.tile = id;
      const cap = document.createElement('span');
      cap.className = 'cap';
      cap.textContent = label;
      t.appendChild(cap);
      stage!.appendChild(t);
    }
    return t;
  }
  function sync() {
    if (!room) return;
    people = [room.localParticipant, ...room.remoteParticipants.values()].map((p: Participant) => p.name || p.identity);
  }
  function attach(track: RemoteTrack | Track, p: Participant) {
    const t = tile(p.identity + (track.source === Track.Source.ScreenShare ? ':screen' : ''), (p.name || p.identity) + (track.source === Track.Source.ScreenShare ? ' (screen)' : ''));
    const el = track.attach();
    if (track.kind === Track.Kind.Audio && p === room?.localParticipant) return;
    t.appendChild(el);
  }
  function detach(track: RemoteTrack | Track) {
    track.detach().forEach((e) => e.remove());
    stage?.querySelectorAll('.tile').forEach((t) => { if (!t.querySelector('video,audio')) t.remove(); });
  }

  onMount(async () => {
    try {
      room = new Room({ adaptiveStream: true, dynacast: true });
      room.on(RoomEvent.TrackSubscribed, (t, _pub, p) => attach(t, p));
      room.on(RoomEvent.TrackUnsubscribed, (t) => detach(t));
      room.on(RoomEvent.LocalTrackPublished, (pub, p) => { if (pub.track) attach(pub.track, p); });
      room.on(RoomEvent.LocalTrackUnpublished, (pub) => { if (pub.track) detach(pub.track); });
      room.on(RoomEvent.ParticipantConnected, sync);
      room.on(RoomEvent.ParticipantDisconnected, sync);
      room.on(RoomEvent.Disconnected, () => { phase = 'left'; });
      await room.connect(url, token);
      phase = 'live';
      sync();
      try { await room.localParticipant.setMicrophoneEnabled(true); } catch { mic = false; }
      try { await room.localParticipant.setCameraEnabled(true); } catch { cam = false; }
    } catch (e: any) {
      phase = 'failed';
      err = e?.message || 'could not join';
    }
  });
  onDestroy(() => { room?.disconnect(); });

  async function toggleMic() { if (!room) return; mic = !mic; await room.localParticipant.setMicrophoneEnabled(mic); }
  async function toggleCam() { if (!room) return; cam = !cam; await room.localParticipant.setCameraEnabled(cam); }
  async function toggleShare() {
    if (!room) return;
    try { sharing = !sharing; await room.localParticipant.setScreenShareEnabled(sharing); } catch { sharing = false; }
  }
  function leave() { room?.disconnect(); }
</script>

<div class="meeting" data-meeting-room>
  {#if phase === 'failed'}
    <p class="muted" role="alert">Could not join the meeting: {err}</p>
  {:else if phase === 'left'}
    <p class="muted">You left the meeting. <a href="/meetings">Back to meetings</a></p>
  {:else}
    <div class="stage" bind:this={stage} data-stage></div>
    <p class="muted small" style="margin:.5rem 0" data-people>In the meeting: {people.join(', ') || name}</p>
    <div class="row wrap controls">
      <button type="button" class="ghost" aria-pressed={mic} onclick={toggleMic}>{mic ? 'Mute' : 'Unmute'}</button>
      <button type="button" class="ghost" aria-pressed={cam} onclick={toggleCam}>{cam ? 'Camera off' : 'Camera on'}</button>
      <button type="button" class="ghost" aria-pressed={sharing} onclick={toggleShare}>{sharing ? 'Stop sharing' : 'Share screen'}</button>
      <button type="button" onclick={leave}>Leave</button>
    </div>
  {/if}
</div>

<style>
  .stage { min-height: 50vh; display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 0.5rem; }
  .stage :global(.tile) { position: relative; background: #000; border-radius: 6px; overflow: hidden; aspect-ratio: 16 / 9; }
  .stage :global(.tile video) { width: 100%; height: 100%; object-fit: cover; }
  .stage :global(.cap) { position: absolute; left: 0.5rem; bottom: 0.5rem; z-index: 1; color: #fff; font-size: 0.8rem; text-shadow: 0 0 4px #000; }
  .controls { margin-top: 0.75rem; gap: 0.5rem; }
</style>
