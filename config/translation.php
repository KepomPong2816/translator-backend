<?php

return [
    'provider' => env('TRANSLATION_PROVIDER', 'mock'),
    'cache_ttl' => (int) env('TRANSLATION_CACHE_TTL', 86400),
    'timeout' => (int) env('TRANSLATION_TIMEOUT', 10),
    'rate_limit_per_minute' => (int) env('TRANSLATION_RATE_LIMIT', 60),

    'openai' => [
        'api_key' => env('OPENAI_API_KEY', ''),
        'base_url' => env('OPENAI_BASE_URL', 'https://api.openai.com/v1'),
        'model' => env('OPENAI_MODEL', 'gpt-4o-mini'),
    ],

    'deepl' => [
        'api_key' => env('DEEPL_API_KEY', ''),
        'base_url' => env('DEEPL_BASE_URL', 'https://api-free.deepl.com/v2'),
    ],
];
