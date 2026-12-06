<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\Controller;
use App\Http\Requests\Api\V1\TranslateRequest;
use App\Services\TranslationService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\Log;
use Throwable;

class TranslationController extends Controller
{
    public function translate(TranslateRequest $request, TranslationService $translationService): JsonResponse
    {
        try {
            $result = $translationService->translate(
                $request->string('text')->toString(),
                $request->string('target_lang')->toString(),
                $request->filled('source_lang') ? $request->string('source_lang')->toString() : null,
            );

            return response()->json([
                'success' => true,
                'data' => $result,
            ]);
        } catch (Throwable $e) {
            Log::warning('Translation request failed', [
                'exception' => $e::class,
                'message' => $e->getMessage(),
            ]);

            return response()->json([
                'success' => false,
                'error' => [
                    'message' => 'Translation service unavailable.',
                ],
            ], 502);
        }
    }
}
