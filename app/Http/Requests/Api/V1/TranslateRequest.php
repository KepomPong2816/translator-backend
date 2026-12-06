<?php

namespace App\Http\Requests\Api\V1;

use Illuminate\Foundation\Http\FormRequest;

class TranslateRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [
            'text' => ['required', 'string', 'min:1', 'max:2000'],
            'target_lang' => ['required', 'string', 'min:2', 'max:10'],
            'source_lang' => ['nullable', 'string', 'min:2', 'max:10'],
        ];
    }
}
