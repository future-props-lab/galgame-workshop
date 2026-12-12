export const modelQueryKeys = {
  catalogFor: (consumer: string) => ["model-catalog", consumer] as const,
};
