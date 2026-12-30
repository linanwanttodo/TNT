// 自动补全过滤的端到端测试用例数据（TS 用例逐条搬运）。
//
// 来源：core/autocomplete/filtering/test/testCases.ts
package test

// AutocompleteFilteringTestOptions 是单条用例的可选开关。
type AutocompleteFilteringTestOptions struct {
	Only bool
}

// AutocompleteFilteringTestInput 是一条过滤测试用例。
// ExpectedCompletion 为 nil 对应 TS 里未写该字段（期望结果为空/undefined）。
type AutocompleteFilteringTestInput struct {
	Description        string
	Filename           string
	Input              string
	LLMOutput          string
	ExpectedCompletion *string
	Options            *AutocompleteFilteringTestOptions
}

func sPtr(v string) *string { return &v }

var TestCasesWithDiff = []AutocompleteFilteringTestInput{
	{
		Description: `Should handle python multi-line string`,
		Filename:    `test.py`,
		Input: `def create_greeting(name):
  greeting = """Hello, """ + name + """!
Welcome to our community. We hope you have a great time here.
If you have any questions, feel free to reach out."""
  return greeting

message = create_greeting("Alice")
print(message)

multi_line_message = """<|fim|>
print(multi_line_message)
`,
		LLMOutput: `This is a multi-line message.
It continues across multiple lines,
which allows for easy reading and formatting.
"""
`,
		ExpectedCompletion: sPtr(`This is a multi-line message.
It continues across multiple lines,
which allows for easy reading and formatting.
"""`),
	},
	{
		Description: `Should autocomplete Rust match arms`,
		Filename:    `main.rs`,
		Input: `
fn get_status_code_description(code: u16) -> &'static str {
    match code {
        200 => "OK",
        404 => "Not Found",
        500 => "Internal Server Error",
        <|fim|>
    }
}
`,
		LLMOutput: `403 => "Forbidden",
        401 => "Unauthorized",
        _ => "Unknown Status",
`,
		ExpectedCompletion: sPtr(`403 => "Forbidden",
        401 => "Unauthorized",
        _ => "Unknown Status",`),
	},
	{
		Description: `Should complete a Markdown code block`,
		Filename:    `test.md`,
		Input:       "\nHere is a sample JavaScript function:\n\n```javascript\nfunction sayHello() {\n  console.log(\"Hello, <|fim|>\n}\n```\n",
		LLMOutput: `world!");
`,
		ExpectedCompletion: sPtr(`world!");`),
	},
	{
		Description: `Should autocomplete Java when inside a block`,
		Filename:    `Main.java`,
		Input: `
public class Main {
    public static void main(String[] args) {
        for (int i = 0; i < 10; i++) {
            if (i % 2 == 0) {
                System.out.println("Even: " + i);
            } else {
<|fim|>
            }
        }
    }
}`,
		LLMOutput: `
                System.out.println("Odd: " + i);
`,
		ExpectedCompletion: sPtr(`
                System.out.println("Odd: " + i);`),
	},
	{
		Description: `Should autocomplete a Markdown heading and preserve formatting`,
		Filename:    `test.md`,
		Input: `# My Document

## Introduction
This is a sample document for testing.

## <|fim|>
### Conclusion
Thank you for reading.
`,
		LLMOutput: `Features
Here is a list of features:
- Feature 1
- Feature 2
`,
		ExpectedCompletion: sPtr(`Features
Here is a list of features:
- Feature 1
- Feature 2`),
	},
	{
		Description: `Should autocomplete a Java method within a class`,
		Filename:    `Calculator.java`,
		Input: `
public class Calculator {
    private double result;

    public Calculator() {
        this.result = 0.0;
    }

    public void add(double number) {
        result += number;
<|fim|>`,
		LLMOutput: `
    }

    public void subtract(double number) {
        result -= number;
    }
`,
		ExpectedCompletion: sPtr(`
    }`),
	},
	{
		Description: `Should filter out consecutive, repeated YAML keys`,
		Filename:    `test.yaml`,
		Input: `
      version: '3'
      services:
        db:
          image: postgres
          environment:
            POSTGRES_USER: user
            POSTGRES_PASSWORD: pass<|fim|>
    `,
		LLMOutput: `
            POSTGRES_DB: mydb
            POSTGRES_DB: mydb
    `,
		ExpectedCompletion: sPtr(`
            POSTGRES_DB: mydb`),
	},
	{
		Description: `Should enforce bracket matching in JSON files`,
		Filename:    `test.json`,
		Input: `{
  "active": true,
  "department": "Product Development",
  "location": {
    "country": "USA",
    "state": "California",
    "city": "San BERNARDINO",
    "coordinates": {
      <|fim|>
    }
  },
  "employees": [
    {
      "name": "John Doe",
      "age": 30,
      "position": "Developer",
      "skills": ["JavaScript", "React", "Node.js"],
      "remote": false,
      "salary": {
        "currency": "USD",
        "amount": 95000
      }
    },
    {
      "name": "Jane Smith",
      "age": 25,
      "position": "Designer",
      "skills": ["Photoshop", "Illustrator"],
      "remote": true,
      "salary": {
        "currency": "USD",
        "amount": 70000
      }
    },
    {
      "name": "Emily Johnson",
      "age": 35,
      "position": "Manager",
      "teamSize": 8,
      "remote": true,
      "skills": ["Leadership", "Project Management"],`,
		LLMOutput: `"latitude": 34.10834,
      "longitude": -117.28977
    }
  },
  "employeeCount": 2,
  "averageAge": 30,
  "remoteFriendly": true,
  "salaryRange": {
    "min": 70000,
    "max": 95000,
    "currency": "USD"
  },
  "skills": {
    "required": ["JavaScript", "React", "Node.js", "Leadership", "Project Management"],
    "optional": ["Photoshop", "Illustrator"]`,
		ExpectedCompletion: sPtr(`"latitude": 34.10834,
      "longitude": -117.28977`),
	},
	{
		Description: `Should return nothing when output is duplicated lines in TypeScript`,
		Filename:    `file.ts`,
		Input: `
async getContextForPath(
    filepath: string,
    astPath: AstPatt,
    language: LanguageName,
    options: ContextOptions = {},
<|fim|>
  ): Promise<AutocompleteCodeSnippet[]> {
    const snippets: AutocompleteCodeSnippet[] = [];
    let parentKey = filepath;
`,
		LLMOutput: `  ): Promise<AutocompleteCodeSnippet[]> {
    const snippets: AutocompleteCodeSnippet[] = [];
    `,
	},
	{
		Description: `Should return partial result when output is duplicated lines in TypeScript`,
		Filename:    `file.ts`,
		Input: `
async getContextForPath(
    filepath: string,
    astPath: AstPatt,
    language: LanguageName,
    options: ContextOptions = {},
<|fim|>
  ): Promise<AutocompleteCodeSnippet[]> {
    const snippets: AutocompleteCodeSnippet[] = [];
    let parentKey = filepath;
`,
		LLMOutput: `console.log('TEST');
      ): Promise<AutocompleteCodeSnippet[]> {
    const snippets: AutocompleteCodeSnippet[] = [];
    `,
		ExpectedCompletion: sPtr(`console.log('TEST');`),
	},
	{
		Description: `Should autocomplete React effect hook`,
		Filename:    `Timer.tsx`,
		Input: `import React, { useState, useEffect } from "react";

export const Timer = () => {
  const [seconds, setSeconds] = useState(0);

  useEffect(() => {
    const interval = setInterval(() => {
      setSeconds(seconds + 1);
    }, 1000);

    <|fim|>;

    return () => clearInterval(interval);
  }, [seconds]);

  return (
    <div>
      <p>{seconds} seconds have passed.</p>
    </div>
  );
};`,
		LLMOutput: `return () => clearInterval(interval);`,
	},
	{
		Description: `Should autocomplete simple return statement in TypeScript`,
		Filename:    `file.ts`,
		Input: `
  multiply(number) {
    this.result *= number;
    return <|fim|>
  }

  divide(number) {
    if (number === 0) {
      throw new Error("Cannot divide by zero");
    }
    this.result /= number;
    return this;
  }
`,
		LLMOutput:          ` this;`,
		ExpectedCompletion: sPtr(`this;`),
	},
	{
		Description: `Should complete YAML list item and preserve structure`,
		Filename:    `test.yaml`,
		Input: `
      services:
        - name: web
          image: nginx
        - name: app<|fim|>
      volumes:
        - volume1
        - volume2
    `,
		LLMOutput: `
          image: node
    `,
		ExpectedCompletion: sPtr(`
          image: node`),
	},
	{
		Description: `Should complete YAML key-value pair inside a nested structure`,
		Filename:    `test.yaml`,
		Input: `
      version: '3'
      services:
        db:
          image: postgres
          environment:
            POSTGRES_USER: user
            POSTGRES_PASSWORD: pass
            POSTGRES_DB: mydb<|fim|>
    `,
		LLMOutput: `
            PGDATA: /var/lib/postgresql/data/pgdata
    `,
		ExpectedCompletion: sPtr(`
            PGDATA: /var/lib/postgresql/data/pgdata`),
	},
	{
		Description: `Should complete YAML block within an existing block`,
		Filename:    `test.yaml`,
		Input: `
      pipelines:
        branches:
          master:
            - step:
                name: Build and Test
                script:
                  - npm install
                  - npm run test
            - step:
                name: Deploy<|fim|>
    `,
		LLMOutput: `
                script:
                  - npm run deploy
    `,
		ExpectedCompletion: sPtr(`
                script:
                  - npm run deploy`),
	},
	{
		Description: `Should autocomplete SQL query with subquery and alias in SELECT clause`,
		Filename:    `complex_query.sql`,
		Input: `SELECT u.id, 
                  u.name, 
                  (SELECT COUNT(*) FROM orders o WHERE o.user_id = u.id) AS order_count
          FROM users u
          WHERE u.active = 1
          <|fim|>`,
		LLMOutput:          ` AND EXISTS (SELECT 1 FROM transactions t WHERE t.user_id = u.id AND t.amount > 100)`,
		ExpectedCompletion: sPtr(`AND EXISTS (SELECT 1 FROM transactions t WHERE t.user_id = u.id AND t.amount > 100)`),
	},
}

var TestCasesWithoutDiff = []AutocompleteFilteringTestInput{
	{
		Description:        `should pass`,
		Filename:           `test.js`,
		Input:              `console.log('Hello <|fim|>!');`,
		LLMOutput:          `World`,
		ExpectedCompletion: sPtr(`World`),
	},
	{
		Description: `Should preserve closing brackets when the opening bracket is not a part of the completion.`,
		Filename:    `test.js`,
		Input: `class Calculator {
  constructor() {
    this.result = 0;
  }

  add(number) {
    this.result += number;
    return this;
  }

  subtract(number) {
    this.result -= number;
    return this;
  }

  multiply(number) {
    this.result *= number;
    return this;
  }

  divide(number) {
    <|fim|>

  getResult() {
    return this.result;
  }

  reset() {
    this.result = 0;
    return this;
  }
}`,
		LLMOutput: `if (number === 0) {
            throw new Error("Cannot divide by zero");
        }
        this.result /= number;
        return this;
    }`,
		ExpectedCompletion: sPtr(`if (number === 0) {
            throw new Error("Cannot divide by zero");
        }
        this.result /= number;
        return this;
    }`),
	},
	{
		Description: `Should multiline-autocomplete CSS blocks`,
		Filename:    `test.css`,
		Input: `body {
  font-family: Arial, sans-serif;
  font-size: 16px;
  color: #333333;
}

h1 {
  font-size: 24px;
  font-weight: bold;
  color: #000000;
}

h4<|fim|>

a {
  text-decoration: none;
  color: #007bff;
}

.container {
  width: 100%;
  max-width: 1200px;
  margin: 0 auto;
  padding: 20px;
}

.button {
  display: inline-block;
  padding: 10px 20px;
  background-color: #007bff;
  color: #ffffff;`,
		LLMOutput: ` {
  font-size: 18px;
  font-weight: bold;
  color: #000000;
}`,
		ExpectedCompletion: sPtr(` {
  font-size: 18px;
  font-weight: bold;
  color: #000000;
}`),
	},
	{
		Description: `Should complete CSS rules inside a nested selector`,
		Filename:    `styles.css`,
		Input: `
.container {
  display: flex;
  justify-content: center;
  align-items: center;
  width: 100%;
  height: 100vh;
  
  .inner {
    <|fim|>
  }
}
`,
		LLMOutput: `width: 50%;
    height: 50%;
    background-color: #f0f0f0;`,
		ExpectedCompletion: sPtr(`width: 50%;
    height: 50%;
    background-color: #f0f0f0;`),
	},
	{
		Description: `Should complete a CSS rule when the property is partially typed`,
		Filename:    `styles.css`,
		Input: `
button {
  border: 2px solid #000;
  border-radius<|fim|>
}`,
		LLMOutput:          `: 5px;`,
		ExpectedCompletion: sPtr(`: 5px;`),
	},
	{
		Description: `Should handle CSS autocomplete with a single bracket present`,
		Filename:    `styles.css`,
		Input: `
.card {
  box-shadow: 0 4px 8px rgba(0,0,0,0.2);
  transition: 0.3s;
  padding: 16px;
  border-bottom-left-radius: <|fim|>px;
  border-bottom-right-radius: 8px;
}
`,
		LLMOutput:          `8`,
		ExpectedCompletion: sPtr(`8`),
	},
	{
		Description: `Should autocomplete CSS pseudoclass`,
		Filename:    `pseudoClass.css`,
		Input: `
input:focus {
  outline: none;
  border: 2px solid <|fim|>;
}
`,
		LLMOutput:          `#4CAF50;`,
		ExpectedCompletion: sPtr(`#4CAF50;`),
	},
	{
		Description: `Should handle CSS variable syntax`,
		Filename:    `variables.css`,
		Input: `
:root {
  --primary-color: #3498db;
  --padding: 10px;
}

.section {
  background-color: var(<|fim|>);
  padding: var(--padding);
}
`,
		LLMOutput:          `--primary-color`,
		ExpectedCompletion: sPtr(`--primary-color`),
	},
	{
		Description: `Should complete CSS grid template columns`,
		Filename:    `grid.css`,
		Input: `
.grid-container {
  display: grid;
  grid-template-columns: repeat(<|fim|>);
  grid-gap: 10px;
}
`,
		LLMOutput:          `3, 1fr`,
		ExpectedCompletion: sPtr(`3, 1fr`),
	},
	{
		Description: `Should complete PHP function inside a class with comments`,
		Filename:    `User.php`,
		Input: `<?php

class User {
    private $name;
    private $email;

    public function __construct($name, $email) {
        $this->name = $name;
        $this->email = $email;
    }

    public function <|fim|>
    
    public function setEmail($email) {
        $this->email = $email;
    }
}`,
		LLMOutput: `getDetails() {
        return "Name: " . $this->name . ", Email: " . $this->email;
    }`,
		ExpectedCompletion: sPtr(`getDetails() {
        return "Name: " . $this->name . ", Email: " . $this->email;
    }`),
	},
	{
		Description: `Should autocomplete PHP function with inline logic`,
		Filename:    `areaCalculator.php`,
		Input: `<?php

function calculateArea($length, $width) {
    <|fim|>
}

echo calculateArea(5, 3);`,
		LLMOutput:          `return $length * $width;`,
		ExpectedCompletion: sPtr(`return $length * $width;`),
	},
	{
		Description: `Should handle PHP completion in the middle of an array`,
		Filename:    `colors.php`,
		Input: `<?php

$colors = array("Red", "Green", <|fim|>);

echo "First color is: " . $colors[0];`,
		LLMOutput:          `"Blue"`,
		ExpectedCompletion: sPtr(`"Blue"`),
	},
	{
		Description: `Should autocomplete React return statements (jsx)`,
		Filename:    `Button.tsx`,
		Input: `import React from "react";

export const Button = ({
  onClick,
  children,
}: {
  children: React.ReactNode;
  onClick: () => void;
}) => {
  return (
<|fim|>
  );
};`,
		LLMOutput: `<button onClick={onClick} className="bg-blue-500 hover:bg-blue-700 text-white font-bold py-2 px-4 rounded">
      {children}
    </button>`,
		ExpectedCompletion: sPtr(`<button onClick={onClick} className="bg-blue-500 hover:bg-blue-700 text-white font-bold py-2 px-4 rounded">
      {children}
    </button>`),
	},
	{
		Description: `Should autocomplete React state initialization`,
		Filename:    `Counter.tsx`,
		Input: `import React, { useState } from "react";

export const Counter = () => {
  const [count, setCount] = useState(<|fim|>);

  return (
    <div>
      <p>You clicked {count} times</p>
      <button onClick={() => setCount(count + 1)}>Click me</button>
    </div>
  );
};`,
		LLMOutput:          `0`,
		ExpectedCompletion: sPtr(`0`),
	},
	{
		Description: `Should autocomplete React component methods`,
		Filename:    `Form.tsx`,
		Input: `import React from "react";

class Form extends React.Component {
  constructor(props) {
    super(props);
    this.state = { name: '' };
  }

  handleChange = (event) => {
    <|fim|>
  }

  handleSubmit = (event) => {
    event.preventDefault();
    alert('A name was submitted: ' + this.state.name);
  }

  render() {
    return (
      <form onSubmit={this.handleSubmit}>
        <label>
          Name:
          <input type="text" value={this.state.name} onChange={this.handleChange} />
        </label>
        <input type="submit" value="Submit" />
      </form>
    );
  }
}`,
		LLMOutput:          `this.setState({ name: event.target.value });`,
		ExpectedCompletion: sPtr(`this.setState({ name: event.target.value });`),
	},
	{
		Description: `Should autocomplete Python function definition`,
		Filename:    `test.py`,
		Input: `def calculate_area(length, width):
    area = length * width
    return area

def calculate_perimeter(length, width):
    <|fim|>
`,
		LLMOutput: `perimeter = 2 * (length + width)
    return perimeter`,
		ExpectedCompletion: sPtr(`perimeter = 2 * (length + width)
    return perimeter`),
	},
	{
		Description: `Should complete Python class method with self`,
		Filename:    `test.py`,
		Input: `class BankAccount:
    def __init__(self, owner, balance=0):
        self.owner = owner
        self.balance = balance

    def deposit(self, amount):
        self.balance += amount
        return self.balance

    def withdraw(self, amount):
        <|fim|>
`,
		LLMOutput: `if amount > self.balance:
            return "Insufficient funds"
        self.balance -= amount
        return self.balance`,
		ExpectedCompletion: sPtr(`if amount > self.balance:
            return "Insufficient funds"
        self.balance -= amount
        return self.balance`),
	},
	{
		Description: `Should autocomplete Python list comprehension`,
		Filename:    `test.py`,
		Input: `squares = [x**2 for x in range(10)]
even_squares = [x for x in squares if x % 2 == 0]
print(even_squares)

odd_squares = [<|fim|>
print(odd_squares)
`,
		LLMOutput:          `x for x in squares if x % 2 != 0`,
		ExpectedCompletion: sPtr(`x for x in squares if x % 2 != 0`),
	},
	{
		Description: `Should autocomplete a simple Go function declaration`,
		Filename:    `simpleFunction.go`,
		Input: `package main

import (
	"fmt"
)

func main() {
	fmt.Println("Hello, World!")
}

func calculateArea<|fim|>`,
		LLMOutput: `(length float64, width float64) float64 {
    return length * width
}`,
		ExpectedCompletion: sPtr(`(length float64, width float64) float64 {
    return length * width
}`),
	},
	{
		Description: `Should handle autocomplete in the middle of a Go struct definition`,
		Filename:    `structDefinition.go`,
		Input: `package main

type Person struct {
    FirstName string
    LastName  string
    Age       int
    Address   Address
}

type Address struct {
    Street string
    City   <|fim|>
}

func main() {}`,
		LLMOutput: `string
    State   string
    ZipCode string
}`,
		ExpectedCompletion: sPtr(`string
    State   string
    ZipCode string`),
	},
	{
		Description: `Should autocomplete a missing Go function body bracket`,
		Filename:    `missingBracket.go`,
		Input: `package main

func add(a int, b int) int {
    return a + b<|fim|>

func multiply(a int, b int) int {
    return a * b
}

func main() {
    result1 := add(2, 3)
    result2 := multiply(4, 5)
    println(result1, result2)
}`,
		LLMOutput: `
}`,
		ExpectedCompletion: sPtr(`
}`),
	},
	{
		Description: `Should autocomplete SQL query with nested functions and missing bracket`,
		Filename:    `_nested_function.sql`,
		Input: `SELECT name, ROUND(AVG(rating), 2) as avg_rating
           FROM movies
           WHERE release_year > 2000 AND director = 'Christopher Nolan'
           GROUP BY name
           HAVING avg_rating > <|fim|>`,
		LLMOutput:          `8.5)`,
		ExpectedCompletion: sPtr(`8.5)`),
	},
	{
		Description: `Should autocomplete SQL script with employee and product tables`,
		Filename:    `database.sql`,
		Input: `
  CREATE TABLE employees (
    id INT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100) NOT NULL,
    age INT NOT NULL,
    position VARCHAR(100)
  );
  
  CREATE TABLE products (
    id INT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100),
    price DECIMAL(8,2) NOT NULL<|fim|> '0.00',
    quantity INT NOT NULL DEFAULT '0'
  );
  
  INSERT INTO employees (name, age, position) VALUES ('John Doe', 30, 'Developer');
  INSERT INTO products (name, price, quantity) VALUES ('Apple', '1.99', '47');
  
  SELECT * FROM products ORDER BY name DESC LIMIT 3;
  SELECT * FROM products WHERE price > '0';
  SELECT * FROM products WHERE quantity > '100';
  SELECT * FROM employees WHERE age > 25;
  `,
		LLMOutput:          ` DEFAULT`,
		ExpectedCompletion: sPtr(` DEFAULT`),
	},
	{
		Description: `Should autocomplete multi-line SQL query with CASE statements`,
		Filename:    `case_statement.sql`,
		Input: `SELECT order_id,
                  order_date,
                  CASE 
                    WHEN status = 'shipped' THEN 'Completed'
                    WHEN status = 'pending' THEN 'Pending Approval'
                    <|fim|>
                  ELSE 'Unknown'
                  END as order_status
           FROM orders`,
		LLMOutput:          `WHEN status = 'cancelled' THEN 'Cancelled'`,
		ExpectedCompletion: sPtr(`WHEN status = 'cancelled' THEN 'Cancelled'`),
	},
	{
		Description: `Should autocomplete HTML paragraph content`,
		Filename:    `test.html`,
		Input: `<html>
<head>
  <title>Document</title>
</head>
<body>
  <p><|fim|></p>
</body>
</html>`,
		LLMOutput:          `This is a paragraph with some sample text.`,
		ExpectedCompletion: sPtr(`This is a paragraph with some sample text.`),
	},
	{
		Description: `Should autocomplete HTML attributes within a tag`,
		Filename:    `test.html`,
		Input: `<div class="card">
  <img src="image.jpg" <|fim|>>
  <div class="container">
    <h4><b>Title</b></h4>
    <p>Description text.</p>
  </div>
</div>`,
		LLMOutput:          `alt="Description of image"`,
		ExpectedCompletion: sPtr(`alt="Description of image"`),
	},
	{
		Description: `Should autocomplete HTML nested tags`,
		Filename:    `test.html`,
		Input: `<ul>
  <li>Item 1</li>
  <li>Item 2</li>
  <li>Item 3</li>
  <li<|fim|></ul>`,
		LLMOutput:          `>Item 4</li>`,
		ExpectedCompletion: sPtr(`>Item 4</li>`),
	},
	{
		Description: `Should complete a class method in Ruby`,
		Filename:    `greeter.rb`,
		Input: `
class Greeter
  def initialize(name)
    @name = name
  end

  def greet
    puts "Hello, <|fim|>
  end
end

g = Greeter.new("World")
g.greet
`,
		LLMOutput:          `#{@name}!`,
		ExpectedCompletion: sPtr(`#{@name}!`),
	},
	{
		Description: `Should complete Ruby if-else block`,
		Filename:    `conditional.rb`,
		Input: `
number = 10

if number > 5
  puts "Number is greater than 5"
<|fim|>
end
`,
		LLMOutput: `else
  puts "Number is 5 or less"`,
		ExpectedCompletion: sPtr(`else
  puts "Number is 5 or less"`),
	},
	{
		Description: `Should complete Ruby array method`,
		Filename:    `array_methods.rb`,
		Input: `
numbers = [1, 2, 3, 4, 5]
squared_numbers = numbers.<|fim|>
`,
		LLMOutput:          `map { |n| n ** 2 }`,
		ExpectedCompletion: sPtr(`map { |n| n ** 2 }`),
	},
	{
		Description: `Should autocomplete Java within a string`,
		Filename:    `App.java`,
		Input: `
public class App {
    public static void main(String[] args) {
        String message = "Hello, <|fim|>";
        System.out.println(message);
    }
}`,
		LLMOutput:          `World`,
		ExpectedCompletion: sPtr(`World`),
	},
	{
		Description:        `Should autocomplete a C++ class definition with a constructor`,
		Filename:           `test.cpp`,
		Input:              `class Vehicle { public: Vehicle(<|fim|>); };`,
		LLMOutput:          `int wheels, double weight`,
		ExpectedCompletion: sPtr(`int wheels, double weight`),
	},
	{
		Description:        `Should complete a C++ method declaration inside a class`,
		Filename:           `test.cpp`,
		Input:              `class Calculator { public: int add(int a, int b); int subtract(int a, int b);<|fim|> };`,
		LLMOutput:          ` int multiply(int a, int b);`,
		ExpectedCompletion: sPtr(` int multiply(int a, int b);`),
	},
	{
		Description: `Should autocomplete C++ for loop syntax`,
		Filename:    `test.cpp`,
		Input: `
    int sum = 0;
    for (int i = 0; i < 10; <|fim|>) {
        sum += i;
    }
    `,
		LLMOutput:          `i++`,
		ExpectedCompletion: sPtr(`i++`),
	},
	{
		Description: `Should autocomplete JSON object inside an array`,
		Filename:    `data.json`,
		Input: `{
  "users": [
    { "id": 1, "name": "Alice" },
    { "id": 2, "name": "Bob" }
    <|fim|>
  ]
}`,
		LLMOutput:          `, { "id": 3, "name": "Charlie" }`,
		ExpectedCompletion: sPtr(`, { "id": 3, "name": "Charlie" }`),
	},
	{
		Description: `Should autocomplete within a CSV record`,
		Filename:    `test.csv`,
		Input: `Name, Age, City
John Doe, 30, New York
Jane Smith<|fim|>`,
		LLMOutput:          `, 25, Los Angeles`,
		ExpectedCompletion: sPtr(`, 25, Los Angeles`),
	},
	{
		Description: `Should complete CSV record when starting in the middle of a word`,
		Filename:    `test.csv`,
		Input: `Product, Price, Quantity
Laptop, 1200, 5
Smart<|fim|>`,
		LLMOutput:          `phone, 800, 10`,
		ExpectedCompletion: sPtr(`phone, 800, 10`),
	},
	{
		Description: `Should complete CSV structure adding closing brackets`,
		Filename:    `test.csv`,
		Input: `ID, Name, JoiningDate
1, Alice, 2023-01-10
2, B<|fim|>`,
		LLMOutput:          `ob, 2023-02-10`,
		ExpectedCompletion: sPtr(`ob, 2023-02-10`),
	},
	{
		Description: `Should autocomplete a Rust function implementation inside a struct`,
		Filename:    `main.rs`,
		Input: `
struct Calculator {
    result: f64,
}

impl Calculator {
    fn new() -> Self {
        Calculator { result: 0.0 }
    }

    fn add(&mut self, number: f64) {
        self.result += number;
    }

    fn subtract(&mut self, number: f64) {
        self.result -= number;
    }

    fn multiply(&mut self, number: f64) {
        self.result *= number;
    }

    fn divide(&mut self, number: f64) {
        if number != 0.0 {
            self.result /= number;
        } else {
            println!("Cannot divide by zero.");
        }
    }

    fn reset(&mut self) {
        self.result = 0.0;
    }

    fn get_result(&self) -> f64 {
        self.result
    }

    fn<|fim|>
}
`,
		LLMOutput: ` divide(&mut self, number: f64) {
    if number != 0.0 {
        self.result /= number;
    } else {
        println!("Cannot divide by zero.");
    }
}`,
		ExpectedCompletion: sPtr(` divide(&mut self, number: f64) {
    if number != 0.0 {
        self.result /= number;
    } else {
        println!("Cannot divide by zero.");
    }`),
	},
	{
		Description: `Should autocomplete Rust struct definition`,
		Filename:    `main.rs`,
		Input: `
struct User {
    id: u32,
    username: String,
    email: String,
    is_active: bool,
    <|fim|>
}

impl User {
    fn new(id: u32, username: String, email: String) -> Self {
        User {
            id,
            username,
            email,
            is_active: true,
        }
    }
}
`,
		LLMOutput: `created_at: String,
    updated_at: String,`,
		ExpectedCompletion: sPtr(`created_at: String,
    updated_at: String,`),
	},
	{
		Description: `Haskell: Nested pattern matching with let bindings`,
		Filename:    `NestedPattern.hs`,
		Input: `module NestedPattern where

data Tree a = Leaf a | Node (Tree a) (Tree a)

sumTree :: Num a => Tree a -> a
sumTree (Leaf x) = x
sumTree (Node left right) =
  let leftSum = <|fim|>
      rightSum = sumTree right
  in leftSum + rightSum`,
		LLMOutput:          `sumTree left`,
		ExpectedCompletion: sPtr(`sumTree left`),
	},
	{
		Description: `Haskell: Complex function with where clause and guards`,
		Filename:    `QuadraticSolver.hs`,
		Input: `module QuadraticSolver where

solveQuadratic :: (Ord a, Floating a) => a -> a -> a -> Maybe (a, a)
solveQuadratic a b c
  | discriminant < 0 = Nothing
  | otherwise = Just (x1, x2)
  where
    discriminant = b^2 - 4*a*c
    sqrtD = sqrt discriminant
    x1 = (-b + sqrtD) / (2*a)
    <|fim|> = (-b - sqrtD) / (2*a)`,
		LLMOutput:          `x2`,
		ExpectedCompletion: sPtr(`x2`),
	},
	{
		Description:        `Haskell: List comprehension with complex filter`,
		Filename:           `PrimeNumbers.hs`,
		Input:              "module PrimeNumbers where\n\nprimesUpTo :: Int -> [Int]\nprimesUpTo n = [x | x <- [2..n], isPrime x]\n  where isPrime num = <|fim|> && all (d -> num `mod` d /= 0) [2..(floor . sqrt $ fromIntegral num)]",
		LLMOutput:          `num > 1`,
		ExpectedCompletion: sPtr(`num > 1`),
	},
	{
		Description: `Should autocomplete Dart class methods`,
		Filename:    `calculator.dart`,
		Input: `
class Calculator {
  double result = 0.0;

  void add(double number) {
    result += number;
  }

  void multiply(double number) {
    result *= number;
  }

  <|fim|>

  double getResult() {
    return result;
  }
}`,
		LLMOutput: `void subtract(double number) {
    result -= number;
  }`,
		ExpectedCompletion: sPtr(`void subtract(double number) {
    result -= number;
  }`),
	},
	{
		Description: `Should handle string interpolation in Dart`,
		Filename:    `greetings.dart`,
		Input: `
void main() {
  var name = "World";
  print('Hello, <|fim|>!');
}`,
		LLMOutput:          `${name}`,
		ExpectedCompletion: sPtr(`${name}`),
	},
	{
		Description: `Should autocomplete within a Dart function body`,
		Filename:    `counter.dart`,
		Input: `
class Counter {
  int count = 0;

  void increment() {
    count++;
  }

  void decrement() {
    <|fim|>

  void reset() {
    count = 0;
  }
}`,
		LLMOutput:          `count--;`,
		ExpectedCompletion: sPtr(`count--;`),
	},
	{
		Description: `Should autocomplete Clojure function definition with missing closing parenthesis`,
		Filename:    `test.clj`,
		Input: `(defn calculate-sum [a b]
  (let [sum (+ a b)]
    (println "The sum is" sum)
    sum<|fim|>`,
		LLMOutput:          `))`,
		ExpectedCompletion: sPtr(`))`),
	},
	{
		Description: `Should autocomplete missing part of a Clojure map within a function`,
		Filename:    `test.clj`,
		Input: `(defn get-user []
  {:username "johndoe"
   :email "johndoe@example.com"
   :age 30
   <|fim|>
  (println "User information loaded"))`,
		LLMOutput:          `:location "Unknown"}`,
		ExpectedCompletion: sPtr(`:location "Unknown"}`),
	},
	{
		Description: `Should autocomplete inside a Clojure vector within a looping construct`,
		Filename:    `test.clj`,
		Input: `(defn odd-numbers []
  (loop [nums [1 3 5<|fim|> 9 11]]
    (when (seq nums)
      (println (first nums))
      (recur (rest nums)))))`,
		LLMOutput:          ` 7,`,
		ExpectedCompletion: sPtr(` 7,`),
	},
	{
		Description: `Should autocomplete R function definition`,
		Filename:    `calculate.R`,
		Input: `
calculate_mean <- function(numbers) {
  total <- sum(numbers)
  <|fim|>
}`,
		LLMOutput: `mean_value <- total / length(numbers)
  return(mean_value)`,
		ExpectedCompletion: sPtr(`mean_value <- total / length(numbers)
  return(mean_value)`),
	},
	{
		Description: `Should complete R loop and print statement`,
		Filename:    `loopPrint.R`,
		Input: `
numbers <- c(1, 2, 3, 4, 5)
for (number in numbers) {
  print(<|fim|>)
}`,
		LLMOutput:          `number)`,
		ExpectedCompletion: sPtr(`number)`),
	},
	{
		Description: `Should autocomplete R data frame creation`,
		Filename:    `dataFrame.R`,
		Input: `
data <- data.frame(
  Name = c("Alice", "Bob", "Charlie"),
  Age = c(25, 30, 35),
  <|fim|>
)`,
		LLMOutput:          `Height = c(165, 180, 175)`,
		ExpectedCompletion: sPtr(`Height = c(165, 180, 175)`),
	},
	{
		Description: `Should autocomplete R if-else statement`,
		Filename:    `condition.R`,
		Input: `
grade <- 85
if (grade >= 90) {
  print("A")
} else if (grade >= 80) {
  <|fim|>
} else {
  print("C")
}`,
		LLMOutput:          `print("B")`,
		ExpectedCompletion: sPtr(`print("B")`),
	},
	{
		Description: `Should autocomplete R ggplot2 plot structure`,
		Filename:    `plot.R`,
		Input: `
library(ggplot2)

ggplot(data=mtcars, aes(x=wt, y=mpg)) +
  geom_point() +
  <|fim|>`,
		LLMOutput:          `geom_smooth(method='lm', se=FALSE)`,
		ExpectedCompletion: sPtr(`geom_smooth(method='lm', se=FALSE)`),
	},
	{
		Description: `Should autocomplete Scala class with a method`,
		Filename:    `Person.scala`,
		Input: `class Person(val name: String, val age: Int) {
      def greet(): String = {
        <|fim|>
      }
  }`,
		LLMOutput:          `s"Hello, my name is $name and I am $age years old."`,
		ExpectedCompletion: sPtr(`s"Hello, my name is $name and I am $age years old."`),
	},
	{
		Description: `Should handle Scala case class with a missing field`,
		Filename:    `Person.scala`,
		Input: `case class Address(city: String, postalCode: String)
  case class Person(name: String, age: Int, address: Address)
  
  val alice = Person("Alice", 30, Address("Wonderland", <|fim|>))`,
		LLMOutput:          `"12345")`,
		ExpectedCompletion: sPtr(`"12345")`),
	},
	{
		Description: `Should autocomplete Scala function with missing body bracket`,
		Filename:    `Math.scala`,
		Input: `object MathUtils {
    def add(a: Int, b: Int): Int = {
      a + b<|fim|>
  
    def multiply(a: Int, b: Int): Int = {
      a * b
    }
  }
  
  object Main extends App {
    println(MathUtils.add(3, 5))
    println(MathUtils.multiply(4, 6))
  }`,
		LLMOutput: `
  }`,
		ExpectedCompletion: sPtr(`
  }`),
	},
	{
		Description: `Should autocomplete C function definition`,
		Filename:    `math_utils.c`,
		Input: `#include <stdio.h>

int add(int a, int b) {
    return a + b;
}

int multiply(int a, int b) {
    return a * b;
}

int subtract(int a, int b) {
    <|fim|>
}

int main() {
    printf("Result: %d", add(2, 3));
    return 0;
}`,
		LLMOutput:          `return a - b;`,
		ExpectedCompletion: sPtr(`return a - b;`),
	},
	{
		Description: `Should handle C struct with missing field initialization`,
		Filename:    `person.c`,
		Input: `#include <stdio.h>

typedef struct {
    char name[50];
    int age;
    float height;
} Person;

int main() {
    Person alice = {"Alice", 30, <|fim|>};
    printf("Name: %s, Age: %d, Height: %.2f", alice.name, alice.age, alice.height);
    return 0;
}`,
		LLMOutput:          `5.5`,
		ExpectedCompletion: sPtr(`5.5`),
	},
	{
		Description: `Should autocomplete C function with missing body bracket`,
		Filename:    `area.c`,
		Input: `#include <stdio.h>

double calculateCircleArea(double radius) {
    const double pi = 3.14159;
    return pi * radius * radius;<|fim|>

double calculateRectangleArea(double length, double width) {
    return length * width;
}

int main() {
    printf("Circle Area: %.2f", calculateCircleArea(5.0));
    printf("Rectangle Area: %.2f", calculateRectangleArea(4.0, 6.0));
    return 0;
}`,
		LLMOutput: `
}`,
		ExpectedCompletion: sPtr(`
}`),
	},
	{
		Description: `Should autocomplete a simple Kotlin function declaration`,
		Filename:    `simpleFunction.kt`,
		Input: `
fun main() {
    println("Hello, World!")
}

fun calculateArea(length: Double, width: Double): Double <|fim|>`,
		LLMOutput: `{
    return length * width
}`,
		ExpectedCompletion: sPtr(`{
    return length * width
}`),
	},
	{
		Description: `Should handle autocomplete inside a Kotlin data class`,
		Filename:    `dataClass.kt`,
		Input: `
data class User(
    val id: Int,
    val name: String,
    val email: String,
    <|fim|>
)`,
		LLMOutput:          `val age: Int`,
		ExpectedCompletion: sPtr(`val age: Int`),
	},
	{
		Description: `Should complete Kotlin if-else structure with missing brackets`,
		Filename:    `controlStructure.kt`,
		Input: `
fun getMax(a: Int, b: Int): Int {
    if (a > b<|fim|>
    } else {
        return b
    }
}`,
		LLMOutput: `) {
        return a`,
		ExpectedCompletion: sPtr(`) {
        return a`),
	},
	{
		Description: `Should autocomplete Solidity function definition`,
		Filename:    `SimpleStorage.sol`,
		Input: `
pragma solidity ^0.8.0;

contract SimpleStorage {
    uint private data;
    
    function set(uint x) public {
        data = x;
    }

    function get() public view returns (uint) {
        <|fim|>
    }
}
  `,
		LLMOutput:          `return data;`,
		ExpectedCompletion: sPtr(`return data;`),
	},
	{
		Description: `Should autocomplete Solidity event with parameters`,
		Filename:    `EventExample.sol`,
		Input: `
pragma solidity ^0.8.0;

contract EventExample {
    event DataStored(uint indexed id, string content);

    function storeData(uint id, string memory content) public {
        emit DataStored(<|fim|>);
    }
}
  `,
		LLMOutput:          `id, content`,
		ExpectedCompletion: sPtr(`id, content`),
	},
	{
		Description: `Should handle Solidity struct definition completion`,
		Filename:    `StructDefinition.sol`,
		Input: `
pragma solidity ^0.8.0;

contract StructExample {
    struct Person {
        string name;
        uint age;
        address wallet;
    }

    Person[] private people;

    function addPerson(string memory name, uint age, address wallet) public {
        people.push(Person(name, age, wallet));
    }

    function getFirstPerson<|fim|>
}
  `,
		LLMOutput: `() public view returns (string memory, uint, address) {
        if (people.length > 0) {
            Person storage person = people[0];
            return (person.name, person.age, person.wallet);
        }
        return ("", 0, address(0));
    }`,
		ExpectedCompletion: sPtr(`() public view returns (string memory, uint, address) {
        if (people.length > 0) {
            Person storage person = people[0];
            return (person.name, person.age, person.wallet);
        }
        return ("", 0, address(0));
    }`),
	},
	{
		Description: `Should autocomplete TypeScript interface properties`,
		Filename:    `User.ts`,
		Input: `
interface User {
  id: number;
  name: string;
  e<|fim|>
}
`,
		LLMOutput: `mail: string;
  age: number;
}`,
		ExpectedCompletion: sPtr(`mail: string;
  age: number;`),
	},
	{
		Description: `Should autocomplete TypeScript interface declarations`,
		Filename:    `autocomplete.ts`,
		Input: `interface AutocompleteDiffSnippet extends BaseAutocompleteSnippet {}

interface AutocompleteCodeSnippet`,
		LLMOutput: ` extends BaseAutocompleteSnippet {
  filepath: string;
}`,
		ExpectedCompletion: sPtr(` extends BaseAutocompleteSnippet {
  filepath: string;
}`),
	},
	{
		Description: `Should autocomplete a TypeScript arrow function inside a variable assignment`,
		Filename:    `mathOperations.ts`,
		Input: `
const addNumbers = (a: number, b: number): number => {
  return a + b;
};

const multiplyNumbers = (a: number, b: number): number => {
  re<|fim|>
}

console.log(multiplyNumbers(2, 3));
`,
		LLMOutput:          `turn a * b;`,
		ExpectedCompletion: sPtr(`turn a * b;`),
	},
	{
		Description: `Should autocomplete a C# class with a constructor and property`,
		Filename:    `Person.cs`,
		Input: `using System;

public class Person
{
    public string Name { get; set; }
    public int Age { get; set; }

    public Person(string name, int <|fim|>
}`,
		LLMOutput: `age)
    {
        Name = name;
        Age = age;
    }`,
		ExpectedCompletion: sPtr(`age)
    {
        Name = name;
        Age = age;
    }`),
	},
	{
		Description: `Should autocomplete a C# interface method`,
		Filename:    `IGreetable.cs`,
		Input: `public interface IGreetable
{
    void <|fim|>
}`,
		LLMOutput:          `Greet();`,
		ExpectedCompletion: sPtr(`Greet();`),
	},
	{
		Description: `Should autocomplete inside C# method with if condition`,
		Filename:    `Calculator.cs`,
		Input: `using System;

public class Calculator
{
    public int Add(int a, int b)
    {
        if(<|fim|>)
        {
            return a + b;
        }
        return 0;
    }
}`,
		LLMOutput:          `a > 0 && b > 0`,
		ExpectedCompletion: sPtr(`a > 0 && b > 0`),
	},
	{
		Description: `Should complete a simple Julia function`,
		Filename:    `simpleFunction.jl`,
		Input: `function calculate_area(length, width)
    <|fim|>
end
`,
		LLMOutput:          `return length * width`,
		ExpectedCompletion: sPtr(`return length * width`),
	},
	{
		Description: `Should autocomplete Julia for loop`,
		Filename:    `loop.jl`,
		Input: `numbers = [1, 2, 3, 4, 5]
squared_numbers = []

for num in numbers
  <|fim|>
end

println(squared_numbers)
`,
		LLMOutput:          `push!(squared_numbers, num^2)`,
		ExpectedCompletion: sPtr(`push!(squared_numbers, num^2)`),
	},
	{
		Description: `Should complete a Julia struct definition`,
		Filename:    `structDefinition.jl`,
		Input: `struct Person
    first_name::String
    last_name::String
    age::Int
    address::Address
end

struct Address
    street::String
    city::String
    <|fim|>
end
`,
		LLMOutput: `state::String
    zip_code::String`,
		ExpectedCompletion: sPtr(`state::String
    zip_code::String`),
	},
	{
		Description: `Should complete a Julia dictionary access`,
		Filename:    `dictionary.jl`,
		Input: `grades = Dict("Alice" => 90, "Bob" => 85, "Eve" => 88)

function get_grade(student_name)
    return grades[<|fim|>]
end

println(get_grade("Alice")) # Should print 90
`,
		LLMOutput:          `student_name`,
		ExpectedCompletion: sPtr(`student_name`),
	},
	{
		Description: `Should complete a Julia module declaration`,
		Filename:    `moduleDeclaration.jl`,
		Input: `module MathOperations

export add, subtract

function add(a, b)
    return a + b
end

function subtract(a, b)
    return a - b
end

<|fim|>
`,
		LLMOutput:          `end`,
		ExpectedCompletion: sPtr(`end`),
	},
	{
		Description: `Should complete F# let-binding with function definition`,
		Filename:    `mathModule.fs`,
		Input: `module MathModule

let calculateArea length width =
    <|fim|>`,
		LLMOutput:          `length * width`,
		ExpectedCompletion: sPtr(`length * width`),
	},
	{
		Description: `Should complete incomplete F# type definition`,
		Filename:    `personType.fs`,
		Input: `type Person = {
    FirstName: string
    LastName: string
    Age: int<|fim|>
}

let john = { FirstName = "John"; LastName = "Doe"; Age = 30 }`,
		LLMOutput: `
    Address: string
}`,
		ExpectedCompletion: sPtr(`
    Address: string`),
	},
	{
		Description: `Should complete F# pattern matching expression`,
		Filename:    `patternMatching.fs`,
		Input: `let describeNumber number =
    match number with
    | 0 -> "Zero"
    | 1 -> "One"
    | <|fim|>`,
		LLMOutput: `2 -> "Two"
    | _ -> "Other"`,
		ExpectedCompletion: sPtr(`2 -> "Two"
    | _ -> "Other"`),
	},
	{
		Description: `Should complete F# list comprehension expression`,
		Filename:    `listComprehension.fs`,
		Input: `let squares = [ for x in 1..10 -> x * x ]
let evenSquares = [ for x in squares do if x % 2 = 0 then yield x ]
let oddSquares = [<|fim|>]`,
		LLMOutput:          ` for x in squares do if x % 2 <> 0 then yield x ]`,
		ExpectedCompletion: sPtr(` for x in squares do if x % 2 <> 0 then yield x ]`),
	},
	{
		Description: `Should complete an F# recursive function`,
		Filename:    `recursiveFunctions.fs`,
		Input: `let rec factorial n =
    if n <= 1 then 1
    else n <|fim|> factorial (n - 1)`,
		LLMOutput:          `*`,
		ExpectedCompletion: sPtr(`*`),
	},
	{
		Description: `Should complete F# member method inside a class type`,
		Filename:    `bankAccount.fs`,
		Input: `type BankAccount(owner: string, initialBalance: float) =
    let mutable balance = initialBalance
    
    member this.Deposit amount =
        balance <- balance + amount
        this
    <|fim|>`,
		LLMOutput: `
    member this.Withdraw amount =
        if amount > balance then
            failwith "Insufficient funds"
        balance <- balance - amount
        this`,
		ExpectedCompletion: sPtr(`
    member this.Withdraw amount =
        if amount > balance then
            failwith "Insufficient funds"
        balance <- balance - amount
        this`),
	},
	{
		Description: `Should complete F# async workflow function`,
		Filename:    `asyncWorkflow.fs`,
		Input: `let fetchDataAsync url =
    async {
        use client = new System.Net.Http.HttpClient()
        <|fim|>
    }`,
		LLMOutput: `let! response = client.GetStringAsync(url)
        return response`,
		ExpectedCompletion: sPtr(`let! response = client.GetStringAsync(url)
        return response`),
	},
	{
		Description: `Should autocomplete SCSS nested class starting inside a rule`,
		Filename:    `styles.scss`,
		Input: `nav {
  display: flex;
  justify-content: space-between;
  .logo {
    font-size: 1.5rem;
    color: #333;

    .brand<|fim|>
  }

  ul {
    list-style: none;
    display: flex;
    gap: 1rem;
  }
}`,
		LLMOutput: `-name {
    font-weight: bold;
    text-transform: uppercase;
}`,
		ExpectedCompletion: sPtr(`-name {
    font-weight: bold;
    text-transform: uppercase;
}`),
	},
	{
		Description: `Should handle SCSS mixin within a class`,
		Filename:    `styles.scss`,
		Input: `.card {
  border: 1px solid #ccc;
  padding: 10px;
  
  @include<|fim|>

  &:hover {
    box-shadow: 0 4px 8px rgba(0, 0, 0, 0.1);
  }
}`,
		LLMOutput:          ` transition(all 0.3s ease);`,
		ExpectedCompletion: sPtr(` transition(all 0.3s ease);`),
	},
	{
		Description: `Should autocomplete SCSS variable in the middle of a statement`,
		Filename:    `styles.scss`,
		Input: `$primary-color: #007bff;
$secondary-color: #6c757d;

.button {
  background-color: <|fim|> color;
  padding: 10px 15px;
  border: none;
  color: #fff;
  border-radius: 4px;
}`,
		LLMOutput:          `$primary-`,
		ExpectedCompletion: sPtr(`$primary-`),
	},
	{
		Description: `Should autocomplete Vue component method`,
		Filename:    `MyComponent.vue`,
		Input: `<template>
  <div>
    <button @click="incrementCounter">Increment</button>
    <p>Count: {{ count }}</p>
  </div>
</template>

<script>
export default {
  data() {
    return {
      count: 0,
    };
  },
  methods: {
    incrementCounter() {
      this.count += 1;
    },
    resetCounter<|fim|>
  },
};
</script>
`,
		LLMOutput: `() {
      this.count = 0;
    }`,
		ExpectedCompletion: sPtr(`() {
      this.count = 0;
    }`),
	},
	{
		Description: `Should autocomplete Vue computed property`,
		Filename:    `UserComponent.vue`,
		Input: `<template>
  <div>
    <p>User Full Name: {{ fullName }}</p>
  </div>
</template>

<script>
export default {
  data() {
    return {
      firstName: 'John',
      lastName: 'Doe',
    };
  },
  computed: {
    fullName<|fim|>
  },
};
</script>
`,
		LLMOutput: `() {
      return this.firstName + ' ' + this.lastName;
    }`,
		ExpectedCompletion: sPtr(`() {
      return this.firstName + ' ' + this.lastName;
    }`),
	},
	{
		Description: `Should autocomplete Vue method using props`,
		Filename:    `TodoItem.vue`,
		Input: `<template>
  <li>
    <p>{{ title }}</p>
    <button @click="completeTodo">Complete</button>
  </li>
</template>

<script>
export default {
  props: {
    title: String,
    completed: Boolean,
  },
  methods: {
    completeTodo() {
      <|fim|> = true;
    }
  },
};
</script>
`,
		LLMOutput:          `this.completed`,
		ExpectedCompletion: sPtr(`this.completed`),
	},
	{
		Description: `Should autocomplete Svelte reactive statement`,
		Filename:    `Counter.svelte`,
		Input: `
<script>
  let count = 0;

  $: <|fim|>

  function handleClick() {
    count += 1;
  }
</script>

<button on:click={handleClick}>
  Clicked {count} times
</button>
`,
		LLMOutput:          `doubledCount = count * 2`,
		ExpectedCompletion: sPtr(`doubledCount = count * 2`),
	},
	{
		Description: `Should autocomplete Svelte component inside HTML`,
		Filename:    `NestedComponent.svelte`,
		Input: `
<script>
  import ChildComponent from './ChildComponent.svelte';
</script>

<main>
  <h1>Hello Svelte</h1>
  <ChildComponent <|fim|> />
</main>
`,
		LLMOutput:          `name="World"`,
		ExpectedCompletion: sPtr(`name="World"`),
	},
	{
		Description: `Should handle autocomplete in Svelte each block`,
		Filename:    `List.svelte`,
		Input: `
<script>
  let items = ["Apple", "Banana", "Cherry"];
</script>

<ul>
  {#each items as item}
    <li>{item}</li>
  {/each<|fim|>
</ul>
`,
		LLMOutput:          `}`,
		ExpectedCompletion: sPtr(`}`),
	},
	{
		Description: `Should handle autocomplete in two similar TypeScript functions`,
		Filename:    `List.svelte`,
		Input: `
import { createClient, RedisClientType } from "redis";
import { IKeyValueStore } from "./index.js";

export class RedisKeyValueStore implements IKeyValueStore {
  private client: RedisClientType;

  constructor(redisUrl: string) {
    this.client = createClient({
      url: redisUrl
        .replace("https://", "redis://")
        .replace("http://", "redis://"),
    });
    this.client.on("connect", () => console.log("Redis Connected"));
    this.client.on("error", (err) => console.log("Redis Client Error", err));
    this.client.connect();
  }
  public async has(tableName: string, key: string): Promise<boolean> {
    return (await this.client.exists(this._getKey(tableName, key))) > 0;
  }

  public async keys(tableName: string): Promise<string[]> {
    const keys = await this.client.keys(this._getTableKey(tableName));
    return keys.map((key) => key.split("::")[1]);
  }

  public async put(
    tableName: string,
    key: string,
    value: string,
  ): Promise<void> {
    await this.client.set(this._getKey(tableName, key), value);
  }

  public async get(
    tableName: string,
    key: string,
  ): Promise<string | undefined> {
    const value = await this.client.get(this._getKey(tableName, key));
    return value ?? undefined;
  }

  public async deleteAll(tableName: string): Promise<void> {
    await this.client.del(this._getTableKey(tableName));
  }

<|fim|>
  

  public async remove(tableName: string, key: string): Promise<boolean> {
    const result = await this.client.del(this._getKey(tableName, key));
    return result > 0;
  }
}
`,
		LLMOutput: `  public async delete(tableName: string, key: string): Promise<void> {
    await this.client.del(this._getKey(tableName, key));
  }`,
		ExpectedCompletion: sPtr(`  public async delete(tableName: string, key: string): Promise<void> {
    await this.client.del(this._getKey(tableName, key));
  }`),
	},
}
