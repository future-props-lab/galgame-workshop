import { useEffect, type RefObject } from "react";
import type {
  GalgameStoryAudioAsset,
  GalgameStoryBlock,
} from "@features/galgame-workshop/api";
import { createAudioLevelMonitor } from "@features/galgame-workshop/editor/lipSync";
import type { StoryPlayerProps } from "@features/galgame-workshop/editor/storyPlayerModel";
import type { useStoryPlayerAudio } from "@features/galgame-workshop/editor/useStoryPlayerAudio";

type Dialogue = Extract<GalgameStoryBlock, { type: "dialogue" }>;
type PlayerAudio = ReturnType<typeof useStoryPlayerAudio>;

export function useStoryPlayerVoicePlayback({
  mode,
  dialogue,
  voiceAsset,
  hasTimelineMaster,
  voiceOffsetMs = 0,
  advanceModeRef,
  advanceRef,
  exportAudioEvent,
  audio,
}: {
  mode: "play" | "edit";
  dialogue?: Dialogue;
  voiceAsset?: GalgameStoryAudioAsset;
  hasTimelineMaster: boolean;
  voiceOffsetMs?: number;
  advanceModeRef: RefObject<"manual" | "auto" | "skip">;
  advanceRef: RefObject<() => void>;
  exportAudioEvent?: NonNullable<
    StoryPlayerProps["exportMode"]
  >["onAudioEvent"];
  audio: PlayerAudio;
}) {
  const {
    channelGenerationRef,
    generationRef,
    mixRef,
    objectUrl,
    setAudioLevelDb,
    setVoicePlaying,
    stopPlaying,
    tryPlay,
    voiceRef,
  } = audio;
  useEffect(() => {
    if (mode === "edit") return;
    channelGenerationRef.current.voice += 1;
    const requestGeneration = channelGenerationRef.current.voice;
    if (voiceRef.current)
      exportAudioEvent?.({ action: "stop", channel: "voice" });
    stopPlaying(voiceRef.current);
    voiceRef.current = null;
    if (hasTimelineMaster || !dialogue?.voiceAssetId || !voiceAsset) return;
    const playerGeneration = generationRef.current;
    let active = true;
    let owned: PlayerAudio["voiceRef"]["current"] = null;
    const isCurrent = () =>
      active &&
      playerGeneration === generationRef.current &&
      requestGeneration === channelGenerationRef.current.voice;
    let autoAdvanceTimer: number | undefined;
    void objectUrl(voiceAsset.fileId)
      .then((url) => {
        if (!isCurrent()) return;
        const element = new Audio(url);
        const playing = {
          audio: element,
          baseVolume: (dialogue.voiceVolume ?? 100) / 100,
          levelMonitor: createAudioLevelMonitor(element, (level) => {
            if (isCurrent()) setAudioLevelDb(level);
          }),
        };
        owned = playing;
        const ownsVoice = () => isCurrent() && voiceRef.current === playing;
        element.volume = playing.baseVolume * (mixRef.current.voice / 100);
        element.currentTime = Math.max(0, voiceOffsetMs) / 1000;
        element.addEventListener("play", () => {
          if (ownsVoice()) setVoicePlaying(true);
        });
        element.addEventListener(
          "play",
          () => {
            if (!ownsVoice()) return;
            exportAudioEvent?.({
              action: "play",
              channel: "voice",
              storyAssetId: voiceAsset.id,
              offsetMs: Math.max(0, voiceOffsetMs),
              volume: playing.baseVolume * (mixRef.current.voice / 100),
              loop: false,
              fadeMs: 0,
            });
          },
          { once: true },
        );
        element.addEventListener("pause", () => {
          if (ownsVoice()) setVoicePlaying(false);
        });
        element.addEventListener("ended", () => {
          if (!ownsVoice()) return;
          setVoicePlaying(false);
          if (advanceModeRef.current === "auto")
            autoAdvanceTimer = window.setTimeout(
              () => advanceRef.current(),
              400,
            );
        });
        voiceRef.current = playing;
        void (async () => {
          await playing.levelMonitor?.resume().catch(() => undefined);
          if (!ownsVoice()) return;
          const started = await tryPlay(element, ownsVoice);
          if (ownsVoice()) setVoicePlaying(started);
        })();
      })
      .catch(() => undefined);
    return () => {
      active = false;
      if (autoAdvanceTimer != null) window.clearTimeout(autoAdvanceTimer);
      if (owned && voiceRef.current === owned) {
        voiceRef.current = null;
        exportAudioEvent?.({ action: "stop", channel: "voice" });
        stopPlaying(owned);
        setVoicePlaying(false);
      }
    };
  }, [
    advanceModeRef,
    advanceRef,
    channelGenerationRef,
    dialogue?.id,
    dialogue?.voiceAssetId,
    dialogue?.voiceVolume,
    exportAudioEvent,
    generationRef,
    hasTimelineMaster,
    mode,
    mixRef,
    objectUrl,
    setAudioLevelDb,
    setVoicePlaying,
    stopPlaying,
    tryPlay,
    voiceAsset,
    voiceOffsetMs,
    voiceRef,
  ]);
}
