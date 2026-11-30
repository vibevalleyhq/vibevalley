export const isOneOf = <const T extends V, V>(values: readonly T[], v: V): v is T => values.some((x) => x === v);
