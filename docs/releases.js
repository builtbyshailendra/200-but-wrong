// Five releases to try, and answers that only the old version got right. They are real, and picked by hand.
export const RELEASES = [
  {
    "title": "Another prompt",
    "text": "Claude Opus 4.5, now with the tools described in the prompt",
    "old": "claude-opus-4-5-20251101-FC",
    "new": "claude-opus-4-5-20251101",
    "examples": [
      {
        "id": "simple_python_243",
        "q": "Who discovered the neutron? Give me detail information.",
        "old": "get_discoverer(discovery: \"neutron\", detail: true)",
        "new": "[get_discoverer(discovery=\"neutron\", detail=true)]",
        "why": "The program that reads this call can't. It expects True, and not true."
      },
      {
        "id": "live_multiple_49-19-0",
        "q": "Ratings and reviews for an interviewer named Charlie Ji?",
        "old": "interviewer_review_get(name: \"Charlie Ji\")",
        "new": "I'll retrieve the ratings and reviews for the interviewer named Charlie Ji. [interviewer_review.get(name=\"Charlie Ji\")]",
        "why": "It should have written the call and nothing else. The program can't read the sentence."
      }
    ]
  },
  {
    "title": "A newer model",
    "text": "From GPT-4.1 to GPT-5.2",
    "old": "gpt-4.1-2025-04-14-FC",
    "new": "gpt-5.2-2025-12-11-FC",
    "examples": [
      {
        "id": "multiple_184",
        "q": "Give me a recipe for a vegetarian pasta with cheese for 2 servings.",
        "old": "recipe_search(dietary_restriction: \"Vegetarian\", ingredients: [\"pasta\", \"cheese\"], servings: 2)",
        "new": "Creamy Cheese &amp; Spinach Vegetarian Pasta (2 servings) Time: 20 minutes Serves: 2 Ingredients - 200 g pasta (penne, …",
        "why": "There was a recipe search. It made up a recipe instead."
      },
      {
        "id": "live_simple_90-51-0",
        "q": "Can you tell me the current temperature in Paris, France?",
        "old": "temperature(location: \"Paris, France\", units: \"Celsius\", time: \"\")",
        "new": "temperature(location: \"Paris, France\", units: \"Celsius\", time: \"2025-12-12T00:00:00Z\")",
        "why": "That isn't now. It is midnight on some day."
      }
    ]
  },
  {
    "title": "A cheaper model",
    "text": "From Claude Sonnet 4.5 to Claude Haiku 4.5",
    "old": "claude-sonnet-4-5-20250929-FC",
    "new": "claude-haiku-4-5-20251001-FC",
    "examples": [
      {
        "id": "simple_python_137",
        "q": "Calculate the projected return on a $5000 investment in ABC company's stock, if the expected annual growth rate is 6% and the holding period is 5 years.",
        "old": "calculate_stock_return(investment_amount: 5000, annual_growth_rate: 0.06, holding_period: 5)",
        "new": "calculate_stock_return(investment_amount: 5000, annual_growth_rate: 6, holding_period: 5)",
        "why": "6 is 600%. The tool's description didn't say so, and the old version had guessed right."
      },
      {
        "id": "simple_python_284",
        "q": "Get information about the pop concerts in New York for next month.",
        "old": "concert_info_get(location: \"New York\", date: \"next month\", genre: \"Pop\")",
        "new": "I'd be happy to help you find pop concerts in New York for next month! However, I need to know the specific month …",
        "why": "It asks back, where the old version had simply searched."
      }
    ]
  },
  {
    "title": "An open model",
    "text": "From GPT-4.1 to Qwen3 32B",
    "old": "gpt-4.1-2025-04-14-FC",
    "new": "Qwen_Qwen3-32B-FC",
    "examples": [
      {
        "id": "simple_python_370",
        "q": "Order three bottles of olive oil and a five pound bag of rice from Safeway in Palo Alto.",
        "old": "safeway_order(location: \"Palo Alto, CA\", items: [\"olive oil\", \"rice\"], quantity: [3, 1])",
        "new": "safeway.order(location: \"Palo Alto\", items: [\"olive oil\", \"rice\"], quantity: [3, 5])",
        "why": "It orders five bags of rice, and not one bag of five pounds."
      },
      {
        "id": "simple_python_399",
        "q": "Find me the best Italian restaurants in New York City with average customer ratings of more than 4 and accepts credit cards.",
        "old": "restaurant_search(location: \"New York City, NY\", cuisine: \"Italian\", rating: 4, accepts_credit_cards: true)",
        "new": "restaurant_search(location: \"New York City, NY\", cuisine: \"Italian\", rating: 5, accepts_credit_cards: true)",
        "why": "It only looks for places with a perfect 5."
      }
    ]
  },
  {
    "title": "A tiny model",
    "text": "From GPT-4.1 to GPT-4.1 nano",
    "old": "gpt-4.1-2025-04-14-FC",
    "new": "gpt-4.1-nano-2025-04-14-FC",
    "examples": [
      {
        "id": "simple_python_102",
        "q": "What's the distance in miles from the Earth to the Moon?",
        "old": "calculate_distance(body1: \"Earth\", body2: \"Moon\", unit: \"miles\")",
        "new": "calculate_distance(body1: \"Earth\", body2: \"Moon\", unit: \"km\")",
        "why": "The question was about miles."
      },
      {
        "id": "simple_python_134",
        "q": "Predict the total expected profit of stocks XYZ in 5 years given I have invested $5000 and annual return rate is 7%.",
        "old": "investment_predictProfit(investment_amount: 5000, annual_return: 0.07, years: 5)",
        "new": "investment_predictProfit(investment_amount: 5000, annual_return: 7, years: 5)",
        "why": "7 is 700%."
      }
    ]
  }
];
