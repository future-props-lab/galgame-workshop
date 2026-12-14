import { useCallback, useEffect, useRef, useState } from "react";
import { fetchApiBlob } from "@platform/api/client";
import type {
  GalgameStoryAudioBlock,
  GalgameStoryFragment,
  GalgameStoryProject,
} from "@features/galgame-workshop/api";
import {
  createAudioLevelMonitor,
  LipSyncLevelTracker,
  type AudioLevelMonitor,
  type LipSyncFrame,
} from "@features/galgame-workshop/editor/lipSync";
import { timelineAudioPlaybackStateAt } from "@features/galgame-workshop/editor/timeline";
import type { TimelineClock } from "@features/galgame-workshop/editor/timelineClock";

export type StoryPlayerMixChannel = "voice" | "bgm" | "ambient" | "sfx";

type PlayingAudio = {
  audio: HTMLAudioElement;
  baseVolume: number;
  sourceBlockId?: string;
  storyAssetId?: string;
  levelMonitor?: AudioLevelMonitor;
};

type TimelinePlayback = {
  fragmentId: string;
  clock: TimelineClock;
  lastPositionMs: number;
  lastPublishedPositionMs: number;
};

export function useStoryPlayerAudio(
  document: GalgameStoryProject,
  mix: Record<StoryPlayerMixChannel, number>,
  onExportAudioEvent?: (event: {
    action: "play" | "stop";
    channel: "voice" | "bgm" | "ambient" | "sfx";
    storyAssetId?: string;
    offsetMs?: number;
    volume?: number;
    loop?: boolean;
    fadeMs?: number;
  }) => void,
) {
  const [autoplayBlocked, setAutoplayBlocked] = useState(false);
  const [timelinePositionMs, setTimelinePositionMs] = useState(0);
  const [timelinePlaying, setTimelinePlaying] = useState(false);
  const [voicePlaying, setVoicePlaying] = useState(false);
  const [audioLevelDb, setAudioLevelDb] = useState<number | null>(null);
  const [mouthFrame, setMouthFrame] = useState<LipSyncFrame>(0);
  const lipSyncTrackerRef = useRef(new LipSyncLevelTracker());
  const mixRef = useRef(mix);
  const voiceRef = useRef<PlayingAudio | null>(null);
  const timelineMasterRef = useRef<PlayingAudio | null>(null);
  const timelineRef = useRef<TimelinePlayback | null>(null);
  const channelRefs = useRef<Record<"bgm" | "ambient", PlayingAudio | null>>({
    bgm: null,
    ambient: null,
  });
  const sfxRef = useRef<PlayingAudio[]>([]);
  const fadingRef = useRef(new Set<PlayingAudio>());
  const urlsRef = useRef(new Map<string, Promise<string>>());
  const pendingRef = useRef(new Set<HTMLAudioElement>());
  const timersRef = useRef(new Set<number>());
  const generationRef = useRef(0);
  const masterRequestRef = useRef<AbortController | null>(null);
  const positionRequestsRef = useRef(new WeakMap<HTMLAudioElement, AbortController>());
  const channelGenerationRef = useRef({ bgm: 0, ambient: 0, sfx: 0, voice: 0 });

  const cancelMasterRequest = useCallback(() => {
    masterRequestRef.current?.abort();
    masterRequestRef.current = null;
  }, []);

  useEffect(() => {
    mixRef.current = mix;
    if (voiceRef.current)
      voiceRef.current.audio.volume =
        voiceRef.current.baseVolume * (mix.voice / 100);
    if (timelineMasterRef.current)
      timelineMasterRef.current.audio.volume =
        timelineMasterRef.current.baseVolume * (mix.voice / 100);
    for (const channel of ["bgm", "ambient"] as const) {
      const playing = channelRefs.current[channel];
      if (playing)
        playing.audio.volume = playing.baseVolume * (mix[channel] / 100);
    }
    for (const playing of sfxRef.current)
      playing.audio.volume = playing.baseVolume * (mix.sfx / 100);
  }, [mix]);

  const clearTimers = useCallback(() => {
    for (const timer of timersRef.current) window.clearInterval(timer);
    timersRef.current.clear();
  }, []);

  const cancelPosition = useCallback((audio: HTMLAudioElement) => {
    positionRequestsRef.current.get(audio)?.abort();
    positionRequestsRef.current.delete(audio);
    pendingRef.current.delete(audio);
  }, []);

  const stopPlaying = useCallback((playing: PlayingAudio | null) => {
    if (!playing) return;
    cancelPosition(playing.audio);
    playing.levelMonitor?.dispose();
    playing.audio.pause();
    playing.audio.removeAttribute("src");
    playing.audio.load();
  }, [cancelPosition]);

  const fadeTo = useCallback(
    (
      playing: PlayingAudio,
      target: number,
      duration: number,
      onDone?: () => void,
    ) => {
      if (duration <= 0) {
        playing.audio.volume = Math.max(0, Math.min(1, target));
        onDone?.();
        return;
      }
      const start = playing.audio.volume;
      const startedAt = performance.now();
      const timer = window.setInterval(() => {
        const progress = Math.min(
          1,
          (performance.now() - startedAt) / duration,
        );
        playing.audio.volume = Math.max(
          0,
          Math.min(1, start + (target - start) * progress),
        );
        if (progress < 1) return;
        window.clearInterval(timer);
        timersRef.current.delete(timer);
        onDone?.();
      }, 50);
      timersRef.current.add(timer);
    },
    [],
  );

  const fadeAndStop = useCallback(
    (playing: PlayingAudio, duration: number) => {
      cancelPosition(playing.audio);
      fadingRef.current.add(playing);
      fadeTo(playing, 0, duration, () => {
        fadingRef.current.delete(playing);
        stopPlaying(playing);
      });
    },
    [cancelPosition, fadeTo, stopPlaying],
  );

  const objectUrl = useCallback((fileId: string) => {
    const existing = urlsRef.current.get(fileId);
    if (existing) return existing;
    const generation = generationRef.current;
    const pending: Promise<string> = fetchApiBlob(`/v1/files/${fileId}/content`).then((blob) => {
      const url = URL.createObjectURL(blob);
      if (generation !== generationRef.current) {
        URL.revokeObjectURL(url);
        throw new Error("player_reset");
      }
      return url;
    }).catch((error) => {
      if (urlsRef.current.get(fileId) === pending) urlsRef.current.delete(fileId);
      throw error;
    });
    urlsRef.current.set(fileId, pending);
    return pending;
  }, []);

  const tryPlay = useCallback(async (
    audio: HTMLAudioElement,
    isActive?: () => boolean,
  ) => {
    const generation = generationRef.current;
    const isCurrent = () =>
      generation === generationRef.current && (!isActive || isActive());
    if (!isCurrent()) return false;
    try {
      await audio.play();
      if (!isCurrent()) return false;
      pendingRef.current.delete(audio);
      return true;
    } catch {
      if (!isCurrent()) return false;
      pendingRef.current.add(audio);
      setAutoplayBlocked(true);
      return false;
    }
  }, []);

  const positionAudio = useCallback(
    (playing: PlayingAudio, offsetMs: number, shouldPlay: boolean) => {
      cancelPosition(playing.audio);
      const request = new AbortController();
      positionRequestsRef.current.set(playing.audio, request);
      const isCurrent = () =>
        !request.signal.aborted &&
        positionRequestsRef.current.get(playing.audio) === request;
      const clearWait = () => {
        playing.audio.removeEventListener("loadedmetadata", apply);
        playing.audio.removeEventListener("error", clearWait);
        request.signal.removeEventListener("abort", clearWait);
      };
      const apply = () => {
        clearWait();
        if (!isCurrent()) return;
        const durationMs = Number.isFinite(playing.audio.duration)
          ? Math.max(0, playing.audio.duration * 1000)
          : 0;
        if (durationMs > 0 && !playing.audio.loop && offsetMs >= durationMs) {
          try {
            playing.audio.currentTime = playing.audio.duration;
          } catch {
            // The media remains paused even if the browser rejects the seek.
          }
          playing.audio.pause();
          return;
        }
        const targetMs =
          durationMs > 0 && playing.audio.loop
            ? offsetMs % durationMs
            : offsetMs;
        try {
          playing.audio.currentTime = Math.max(0, targetMs) / 1000;
        } catch {
          return;
        }
        if (shouldPlay) void tryPlay(playing.audio, isCurrent);
        else playing.audio.pause();
      };
      if (offsetMs > 0 && playing.audio.readyState < 1) {
        playing.audio.addEventListener("loadedmetadata", apply, {
          once: true,
        });
        playing.audio.addEventListener("error", clearWait, { once: true });
        request.signal.addEventListener("abort", clearWait, { once: true });
        if (!shouldPlay) playing.audio.pause();
        return;
      }
      apply();
    },
    [cancelPosition, tryPlay],
  );

  const stopChannel = useCallback(
    (channel: "bgm" | "ambient" | "sfx", fadeMs: number) => {
      channelGenerationRef.current[channel] += 1;
      if (channel === "sfx") {
        const active = [...sfxRef.current];
        sfxRef.current = [];
        if (active.length)
          onExportAudioEvent?.({ action: "stop", channel, fadeMs });
        for (const playing of active) {
          if (fadeMs > 0) fadeAndStop(playing, fadeMs);
          else stopPlaying(playing);
        }
        return;
      }
      const playing = channelRefs.current[channel];
      channelRefs.current[channel] = null;
      if (!playing) return;
      onExportAudioEvent?.({ action: "stop", channel, fadeMs });
      if (fadeMs > 0) fadeAndStop(playing, fadeMs);
      else stopPlaying(playing);
    },
    [fadeAndStop, onExportAudioEvent, stopPlaying],
  );

  const executeAudioBlock = useCallback(
    (
      block: GalgameStoryAudioBlock,
      options: {
        offsetMs?: number;
        shouldPlay?: boolean;
        skipFade?: boolean;
      } = {},
    ) => {
      if (block.action === "stop") {
        stopChannel(block.channel, block.fadeMs);
        return;
      }
      const asset = (document.assets ?? []).find(
        (candidate) =>
          candidate.type === "audio" && candidate.id === block.assetId,
      );
      if (!asset || asset.type !== "audio") return;
      const channel = block.channel;
      if (channel !== "sfx") stopChannel(channel, block.fadeMs);
      const requestGeneration =
        channel === "sfx"
          ? channelGenerationRef.current.sfx
          : ++channelGenerationRef.current[channel];
      const playerGeneration = generationRef.current;
      void objectUrl(asset.fileId)
        .then((url) => {
          if (
            playerGeneration !== generationRef.current ||
            requestGeneration !== channelGenerationRef.current[channel]
          )
            return;
          if (channel === "sfx" && sfxRef.current.length >= 8)
            stopPlaying(sfxRef.current.shift() ?? null);
          const audio = new Audio(url);
          const playing = {
            audio,
            baseVolume: block.volume / 100,
            sourceBlockId: block.id,
            storyAssetId: asset.id,
          };
          audio.loop = block.loop;
          const target = playing.baseVolume * (mixRef.current[channel] / 100);
          const fadeMs = options.skipFade ? 0 : block.fadeMs;
          audio.volume = fadeMs > 0 ? 0 : target;
          if (channel === "sfx") {
            sfxRef.current.push(playing);
            audio.addEventListener(
              "ended",
              () => {
                sfxRef.current = sfxRef.current.filter(
                  (candidate) => candidate !== playing,
                );
                stopPlaying(playing);
              },
              { once: true },
            );
          } else channelRefs.current[channel] = playing;
          audio.addEventListener(
            "play",
            () =>
              onExportAudioEvent?.({
                action: "play",
                channel,
                storyAssetId: asset.id,
                offsetMs: Math.max(0, audio.currentTime * 1000),
                volume: target,
                loop: block.loop,
                fadeMs,
              }),
            { once: true },
          );
          positionAudio(
            playing,
            Math.max(0, options.offsetMs ?? 0),
            options.shouldPlay ?? true,
          );
          if (fadeMs > 0) fadeTo(playing, target, fadeMs);
        })
        .catch(() => undefined);
    },
    [
      document.assets,
      fadeTo,
      objectUrl,
      onExportAudioEvent,
      positionAudio,
      stopChannel,
      stopPlaying,
    ],
  );

  const syncTimelineChannel = useCallback(
    (
      channel: "bgm" | "ambient",
      fragment: GalgameStoryFragment,
      milliseconds: number,
      shouldPlay: boolean,
    ) => {
      const state = timelineAudioPlaybackStateAt(fragment, milliseconds)[channel];
      if (!state) {
        stopChannel(channel, 0);
        return;
      }
      const offsetMs = Math.max(0, milliseconds - state.startedAtMs);
      const current = channelRefs.current[channel];
      if (current?.sourceBlockId === state.block.id) {
        positionAudio(current, offsetMs, shouldPlay);
        return;
      }
      executeAudioBlock(state.block, {
        offsetMs,
        shouldPlay,
        skipFade: true,
      });
    },
    [executeAudioBlock, positionAudio, stopChannel],
  );

  const syncTimelineBgm = useCallback(
    (
      fragment: GalgameStoryFragment,
      milliseconds: number,
      shouldPlay: boolean,
    ) => syncTimelineChannel("bgm", fragment, milliseconds, shouldPlay),
    [syncTimelineChannel],
  );

  const syncTimelineAmbient = useCallback(
    (
      fragment: GalgameStoryFragment,
      milliseconds: number,
      shouldPlay: boolean,
    ) => syncTimelineChannel("ambient", fragment, milliseconds, shouldPlay),
    [syncTimelineChannel],
  );

  const syncTimelineMaster = useCallback(
    async (
      fragment: GalgameStoryFragment,
      milliseconds: number,
      shouldPlay: boolean,
    ) => {
      cancelMasterRequest();
      const request = new AbortController();
      masterRequestRef.current = request;
      const playerGeneration = generationRef.current;
      const isCurrent = () =>
        !request.signal.aborted &&
        masterRequestRef.current === request &&
        playerGeneration === generationRef.current;
      const config = fragment.timeline?.masterAudio;
      if (!config) return true;
      const asset = (document.assets ?? []).find(
        (candidate) =>
          candidate.type === "audio" &&
          candidate.id === config.assetId &&
          candidate.role === "timelineMaster",
      );
      if (!asset || asset.type !== "audio") return false;
      let playing = timelineMasterRef.current;
      if (playing?.storyAssetId !== asset.id) {
        timelineMasterRef.current = null;
        stopPlaying(playing);
        if (playing) setVoicePlaying(false);
        const url = await objectUrl(asset.fileId).catch(() => undefined);
        if (!url || !isCurrent()) return false;
        const audio = new Audio(url);
        const ownsMedia = () =>
          playerGeneration === generationRef.current &&
          timelineMasterRef.current?.audio === audio;
        playing = {
          audio,
          storyAssetId: asset.id,
          baseVolume: config.volume / 100,
          levelMonitor: createAudioLevelMonitor(audio, (level) => {
            if (ownsMedia()) setAudioLevelDb(level);
          }),
        };
        audio.volume = playing.baseVolume * (mixRef.current.voice / 100);
        audio.addEventListener("play", () => {
          if (ownsMedia()) setVoicePlaying(true);
        });
        const stopped = () => {
          if (ownsMedia()) setVoicePlaying(false);
        };
        audio.addEventListener("pause", stopped);
        audio.addEventListener("ended", stopped);
        timelineMasterRef.current = playing;
      } else {
        playing.baseVolume = config.volume / 100;
        playing.audio.volume =
          playing.baseVolume * (mixRef.current.voice / 100);
      }
      try {
        playing.audio.currentTime = Math.max(0, milliseconds) / 1000;
      } catch {
        // loadedmetadata below retries the exact seek before playback starts.
      }
      if (playing.audio.readyState < 1) {
        const loaded = await new Promise<boolean>((resolve) => {
          const onLoaded = () => {
            cleanup();
            resolve(true);
          };
          const onError = () => {
            cleanup();
            resolve(false);
          };
          const cleanup = () => {
            playing?.audio.removeEventListener("loadedmetadata", onLoaded);
            playing?.audio.removeEventListener("error", onError);
            request.signal.removeEventListener("abort", onError);
          };
          playing?.audio.addEventListener("loadedmetadata", onLoaded, {
            once: true,
          });
          playing?.audio.addEventListener("error", onError, { once: true });
          request.signal.addEventListener("abort", onError, { once: true });
          playing?.audio.load();
        });
        if (!loaded || !isCurrent()) return false;
      }
      try {
        playing.audio.currentTime = Math.max(0, milliseconds) / 1000;
      } catch {
        return false;
      }
      if (!shouldPlay) {
        playing.audio.pause();
        return true;
      }
      await playing.levelMonitor?.resume().catch(() => undefined);
      if (!isCurrent()) return false;
      return tryPlay(playing.audio, isCurrent);
    },
    [
      document.assets,
      cancelMasterRequest,
      generationRef,
      mixRef,
      objectUrl,
      setAudioLevelDb,
      setVoicePlaying,
      stopPlaying,
      tryPlay,
    ],
  );

  const reconcileTimelineAudio = useCallback(
    (fragment: GalgameStoryFragment, milliseconds: number) => {
      const shouldPlay = timelineRef.current?.clock.isPlaying ?? false;
      stopChannel("sfx", 0);
      syncTimelineBgm(fragment, milliseconds, shouldPlay);
      syncTimelineAmbient(fragment, milliseconds, shouldPlay);
      void syncTimelineMaster(fragment, milliseconds, shouldPlay);
    },
    [
      stopChannel,
      syncTimelineAmbient,
      syncTimelineBgm,
      syncTimelineMaster,
      timelineRef,
    ],
  );

  const pauseTimelineMaster = useCallback(() => {
    cancelMasterRequest();
    timelineMasterRef.current?.audio.pause();
  }, [cancelMasterRequest]);

  const timelineMasterPositionMs = useCallback(() => {
    const seconds = timelineMasterRef.current?.audio.currentTime;
    return seconds != null && Number.isFinite(seconds)
      ? Math.max(0, seconds * 1000)
      : undefined;
  }, []);

  const cleanupPlayback = useCallback(() => {
    generationRef.current += 1;
    cancelMasterRequest();
    for (const channel of ["voice", "bgm", "ambient", "sfx"] as const)
      channelGenerationRef.current[channel] += 1;
    clearTimers();
    for (const playing of fadingRef.current) stopPlaying(playing);
    fadingRef.current.clear();
    timelineRef.current?.clock.dispose();
    timelineRef.current = null;
    stopPlaying(voiceRef.current);
    voiceRef.current = null;
    stopPlaying(timelineMasterRef.current);
    timelineMasterRef.current = null;
    stopPlaying(channelRefs.current.bgm);
    stopPlaying(channelRefs.current.ambient);
    channelRefs.current = { bgm: null, ambient: null };
    for (const playing of sfxRef.current) stopPlaying(playing);
    sfxRef.current = [];
    pendingRef.current.clear();
    for (const pending of urlsRef.current.values())
      void pending
        .then((url) => URL.revokeObjectURL(url))
        .catch(() => undefined);
    urlsRef.current.clear();
    setAutoplayBlocked(false);
    setTimelinePositionMs(0);
    setTimelinePlaying(false);
    setVoicePlaying(false);
    setAudioLevelDb(null);
    setMouthFrame(0);
    lipSyncTrackerRef.current.reset();
  }, [cancelMasterRequest, clearTimers, stopPlaying]);

  return {
    autoplayBlocked,
    setAutoplayBlocked,
    timelinePositionMs,
    setTimelinePositionMs,
    timelinePlaying,
    setTimelinePlaying,
    voicePlaying,
    setVoicePlaying,
    audioLevelDb,
    setAudioLevelDb,
    mouthFrame,
    setMouthFrame,
    lipSyncTrackerRef,
    mixRef,
    voiceRef,
    timelineMasterRef,
    timelineRef,
    channelRefs,
    sfxRef,
    pendingRef,
    generationRef,
    channelGenerationRef,
    stopPlaying,
    fadeAndStop,
    objectUrl,
    tryPlay,
    stopChannel,
    executeAudioBlock,
    syncTimelineBgm,
    syncTimelineAmbient,
    syncTimelineMaster,
    reconcileTimelineAudio,
    pauseTimelineMaster,
    timelineMasterPositionMs,
    cleanupPlayback,
  };
}
