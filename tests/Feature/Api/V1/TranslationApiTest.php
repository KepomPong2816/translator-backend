<?php

namespace Tests\Feature\Api\V1;

use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Laravel\Sanctum\Sanctum;
use Tests\TestCase;

class TranslationApiTest extends TestCase
{
    use RefreshDatabase;

    protected function setUp(): void
    {
        parent::setUp();
        Cache::flush();
    }

    public function test_translate_requires_authentication(): void
    {
        $this->postJson('/api/v1/translate', [
            'text' => 'Hello world',
            'target_lang' => 'id',
        ])->assertStatus(401);
    }

    public function test_translate_validates_input(): void
    {
        Sanctum::actingAs(User::factory()->create());

        $this->postJson('/api/v1/translate', [
            'text' => '',
            'target_lang' => '',
        ])->assertStatus(422)
            ->assertJsonValidationErrors(['text', 'target_lang']);
    }

    public function test_translate_caches_identical_text_and_target_lang(): void
    {
        config([
            'translation.provider' => 'openai',
            'translation.openai.api_key' => 'test-secret-key',
            'translation.openai.base_url' => 'https://api.openai.com/v1',
        ]);

        Http::fake([
            'https://api.openai.com/v1/chat/completions' => Http::response([
                'choices' => [
                    ['message' => ['content' => 'Halo dunia']],
                ],
            ], 200),
        ]);

        Sanctum::actingAs(User::factory()->create());

        $first = $this->postJson('/api/v1/translate', [
            'text' => 'Hello world',
            'target_lang' => 'id',
        ]);

        $first->assertOk()
            ->assertExactJson([
                'success' => true,
                'data' => [
                    'original_text' => 'Hello world',
                    'translated_text' => 'Halo dunia',
                    'cached' => false,
                ],
            ]);

        $second = $this->postJson('/api/v1/translate', [
            'text' => 'Hello world',
            'target_lang' => 'id',
        ]);

        $second->assertOk()
            ->assertExactJson([
                'success' => true,
                'data' => [
                    'original_text' => 'Hello world',
                    'translated_text' => 'Halo dunia',
                    'cached' => true,
                ],
            ]);

        Http::assertSentCount(1);

        $differentTarget = $this->postJson('/api/v1/translate', [
            'text' => 'Hello world',
            'target_lang' => 'es',
        ]);

        $differentTarget->assertOk()
            ->assertJsonPath('data.cached', false);

        Http::assertSentCount(2);
    }

    public function test_translate_rate_limits_per_user(): void
    {
        config([
            'translation.provider' => 'mock',
            'translation.rate_limit_per_minute' => 2,
        ]);

        Sanctum::actingAs(User::factory()->create());

        $this->postJson('/api/v1/translate', ['text' => 'One', 'target_lang' => 'id'])->assertOk();
        $this->postJson('/api/v1/translate', ['text' => 'Two', 'target_lang' => 'id'])->assertOk();
        $this->postJson('/api/v1/translate', ['text' => 'Three', 'target_lang' => 'id'])->assertStatus(429);
    }

    public function test_translate_returns_502_when_upstream_fails(): void
    {
        config([
            'translation.provider' => 'openai',
            'translation.openai.api_key' => 'test-secret-key',
            'translation.openai.base_url' => 'https://api.openai.com/v1',
        ]);

        Http::fake([
            'https://api.openai.com/v1/chat/completions' => Http::response(['error' => 'upstream down'], 500),
        ]);

        Sanctum::actingAs(User::factory()->create());

        $this->postJson('/api/v1/translate', [
            'text' => 'Hello world',
            'target_lang' => 'id',
        ])->assertStatus(502)
            ->assertJsonPath('success', false)
            ->assertJsonPath('error.message', 'Translation service unavailable.');
    }
}
