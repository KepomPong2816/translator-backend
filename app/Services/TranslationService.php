<?php

namespace App\Services;

use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use InvalidArgumentException;
use RuntimeException;

class TranslationService
{
    /**
     * Translate source dialog text with caching keyed by source text, target language, and source language.
     *
     * @return array{original_text: string, translated_text: string, cached: bool}
     */
    public function translate(string $sourceText, string $targetLang, ?string $sourceLang = null): array
    {
        $normalizedText = trim($sourceText);
        $target = strtolower(trim($targetLang));
        $source = $sourceLang ? strtolower(trim($sourceLang)) : 'auto';

        $cacheKey = 'translation:'.hash('sha256', $normalizedText.'|'.$target.'|'.$source);

        $cached = true;
        $translatedText = Cache::remember(
            $cacheKey,
            now()->addSeconds((int) config('translation.cache_ttl', 86400)),
            function () use (&$cached, $normalizedText, $target, $source): string {
                $cached = false;

                return $this->callProvider($normalizedText, $target, $source);
            }
        );

        return [
            'original_text' => $normalizedText,
            'translated_text' => $translatedText,
            'cached' => $cached,
        ];
    }

    protected function callProvider(string $text, string $targetLang, string $sourceLang): string
    {
        $provider = strtolower((string) config('translation.provider', 'mock'));

        return match ($provider) {
            'mock' => "[{$targetLang}] {$text}",
            'openai' => $this->translateViaOpenAI($text, $targetLang, $sourceLang),
            'deepl' => $this->translateViaDeepL($text, $targetLang, $sourceLang),
            default => throw new InvalidArgumentException("Unsupported translation provider [{$provider}]."),
        };
    }

    protected function translateViaOpenAI(string $text, string $targetLang, string $sourceLang): string
    {
        $apiKey = (string) config('translation.openai.api_key', '');
        if ($apiKey === '') {
            throw new RuntimeException('OpenAI API key is not configured.');
        }

        $baseUrl = rtrim((string) config('translation.openai.base_url', 'https://api.openai.com/v1'), '/');
        $model = (string) config('translation.openai.model', 'gpt-4o-mini');
        $timeout = (int) config('translation.timeout', 10);

        $sourceHint = $sourceLang === 'auto' ? 'auto-detected language' : $sourceLang;

        $response = Http::timeout($timeout)
            ->withToken($apiKey)
            ->acceptJson()
            ->post("{$baseUrl}/chat/completions", [
                'model' => $model,
                'temperature' => 0.1,
                'messages' => [
                    [
                        'role' => 'system',
                        'content' => "You translate on-screen dialog from {$sourceHint} to {$targetLang}. Return only the translated text without quotes or commentary.",
                    ],
                    [
                        'role' => 'user',
                        'content' => $text,
                    ],
                ],
            ]);

        if ($response->failed()) {
            throw new RuntimeException('OpenAI translation request failed with status '.$response->status().'.');
        }

        $translated = trim((string) $response->json('choices.0.message.content', ''));
        if ($translated === '') {
            throw new RuntimeException('OpenAI returned an empty translation.');
        }

        return $translated;
    }

    protected function translateViaDeepL(string $text, string $targetLang, string $sourceLang): string
    {
        $apiKey = (string) config('translation.deepl.api_key', '');
        if ($apiKey === '') {
            throw new RuntimeException('DeepL API key is not configured.');
        }

        $baseUrl = rtrim((string) config('translation.deepl.base_url', 'https://api-free.deepl.com/v2'), '/');
        $timeout = (int) config('translation.timeout', 10);

        $payload = [
            'text' => [$text],
            'target_lang' => strtoupper($targetLang),
        ];
        if ($sourceLang !== 'auto') {
            $payload['source_lang'] = strtoupper($sourceLang);
        }

        $response = Http::timeout($timeout)
            ->withHeaders(['Authorization' => "DeepL-Auth-Key {$apiKey}"])
            ->acceptJson()
            ->post("{$baseUrl}/translate", $payload);

        if ($response->failed()) {
            throw new RuntimeException('DeepL translation request failed with status '.$response->status().'.');
        }

        $translated = trim((string) $response->json('translations.0.text', ''));
        if ($translated === '') {
            throw new RuntimeException('DeepL returned an empty translation.');
        }

        return $translated;
    }
}
